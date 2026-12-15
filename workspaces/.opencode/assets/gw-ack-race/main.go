// 网关回执覆盖模型（discrete-event simulation）
//
// 这不是网关源码，而是按 2026-12-07 网关日志的行为抽象出来的模型：
//   - 同网关命令串行，相邻发布间隔 interval（默认 300ms）；
//   - 网关只保留一个 pending requestId；
//   - 第二条命令到达时覆盖第一条；
//   - 设备/BLE mesh 对每个帧都会回响应，但网关用“当前 pending”拼回执；
//   - 边缘 tracker 5s 超时，1s/3s 退避重试，最多 3 次（含首次）。
//
// 目的：验证“网关在 interval 内返回就不会被覆盖”这个边界，以及
// 增大 interval、网关按队列匹配、边缘去重三种做法的效果。
package main

import (
	"container/heap"
	"flag"
	"fmt"
	"time"
)

type Kind int

const (
	kindPublishStart Kind = iota
	kindPublishEnd
	kindGatewayRecv
	kindGatewayFrame
	kindDeviceResp
	kindAckRecv
	kindAckTimeout
	kindRetry
)

type Event struct {
	at       time.Duration
	kind     Kind
	id       string // 逻辑 requestId：A/B
	attempt  int
	physical string // 设备实际响应的帧
	seq      int
}

type EventHeap []*Event

func (h EventHeap) Len() int { return len(h) }
func (h EventHeap) Less(i, j int) bool {
	if h[i].at != h[j].at {
		return h[i].at < h[j].at
	}
	return h[i].seq < h[j].seq
}
func (h EventHeap) Swap(i, j int) { h[i], h[j] = h[j], h[i] }
func (h *EventHeap) Push(x any)   { *h = append(*h, x.(*Event)) }
func (h *EventHeap) Pop() any {
	old := *h
	n := len(old)
	e := old[n-1]
	*h = old[:n-1]
	return e
}

type record struct {
	id        string
	device    string
	payload   string
	response  string
	attempt   int
	published int
	acked     bool
	failed    bool
	dropped   bool
	ackTime   time.Duration
	lastStart time.Duration
}

type lastCommand struct {
	payload string
	at      time.Duration
}

type sim struct {
	name    string
	verbose bool
	now     time.Duration
	events  EventHeap
	seq     int
	logs    []string

	// edge dispatcher
	interval   time.Duration
	publishDur time.Duration
	net        time.Duration

	// edge ack tracker
	ackTimeout  time.Duration
	maxAttempts int
	backoffs    []time.Duration
	dedupe      bool
	dedupeWin   time.Duration

	// gateway
	mode        string // single | queue
	pending     string
	queue       []string
	frameDelay  time.Duration
	deviceDelay time.Duration
	ackNet      time.Duration

	records      map[string]*record
	acks         map[string]int
	lastByDevice map[string]lastCommand
}

func ms(v int) time.Duration { return time.Duration(v) * time.Millisecond }

func newSim(sc scenario) *sim {
	s := &sim{
		name:         sc.name,
		verbose:      sc.verbose,
		events:       EventHeap{},
		interval:     sc.interval,
		publishDur:   ms(4),
		net:          ms(2),
		ackTimeout:   ms(5000),
		maxAttempts:  3,
		backoffs:     []time.Duration{ms(1000), ms(3000), ms(5000)},
		dedupe:       sc.dedupe,
		dedupeWin:    ms(1000),
		mode:         sc.mode,
		frameDelay:   0,
		deviceDelay:  sc.gatewayDelay - ms(2),
		ackNet:       ms(2),
		records:      map[string]*record{},
		acks:         map[string]int{},
		lastByDevice: map[string]lastCommand{},
	}
	heap.Init(&s.events)
	return s
}

func (s *sim) push(at time.Duration, kind Kind, id string, attempt int, physical string) {
	s.seq++
	heap.Push(&s.events, &Event{at: at, kind: kind, id: id, attempt: attempt, physical: physical, seq: s.seq})
}

func (s *sim) logf(format string, args ...any) {
	line := fmt.Sprintf("%8.3fms  %s", float64(s.now)/float64(time.Millisecond), fmt.Sprintf(format, args...))
	s.logs = append(s.logs, line)
	if s.verbose {
		fmt.Println(line)
	}
}

func (s *sim) submit(id, payload, response string, at time.Duration) {
	s.records[id] = &record{id: id, device: "C14482010373", payload: payload, response: response}
	s.push(at, kindPublishStart, id, 1, "")
}

func (s *sim) startAttempt(id string, attempt int) {
	r := s.records[id]
	if r == nil || r.acked || r.dropped {
		return
	}
	if attempt == 1 && s.dedupe {
		if last, ok := s.lastByDevice[r.device]; ok && last.payload == r.payload && s.now-last.at < s.dedupeWin {
			r.dropped = true
			s.logf("EDGE dedupe %s（同设备同 payload，%s 内）", id, s.dedupeWin)
			return
		}
	}
	r.attempt = attempt
	r.published++
	r.lastStart = s.now
	s.lastByDevice[r.device] = lastCommand{payload: r.payload, at: s.now}
	s.logf("EDGE publish %s attempt=%d", id, attempt)
	s.push(s.now+s.publishDur, kindPublishEnd, id, attempt, "")
	s.push(s.now+s.net, kindGatewayRecv, id, attempt, "")
	s.push(s.now+s.ackTimeout, kindAckTimeout, id, attempt, "")
}

func (s *sim) gatewayRecv(id string) {
	r := s.records[id]
	if r == nil || r.dropped || r.acked {
		return
	}
	if s.mode == "single" {
		s.pending = id
		s.logf("GW  recv %s -> pending=%s", id, s.pending)
	} else {
		s.queue = append(s.queue, id)
		s.logf("GW  recv %s -> queue=%v", id, s.queue)
	}
	s.push(s.now+s.frameDelay, kindGatewayFrame, id, 0, "")
}

func (s *sim) gatewayFrame(id string) {
	s.logf("GW  send frame %s", id)
	s.push(s.now+s.deviceDelay, kindDeviceResp, id, 0, id)
}

func (s *sim) deviceResp(physical string) {
	var ackID string
	if s.mode == "single" {
		ackID = s.pending
	} else {
		if len(s.queue) == 0 {
			s.logf("GW  device resp %s but queue empty", physical)
			return
		}
		ackID = s.queue[0]
		s.queue = s.queue[1:]
	}
	resp := ""
	if r := s.records[physical]; r != nil {
		resp = r.response
	}
	s.logf("DEV resp physical=%s data=%s -> GW ack id=%s", physical, resp, ackID)
	s.push(s.now+s.ackNet, kindAckRecv, ackID, 0, physical)
}

func (s *sim) ackRecv(id, physical string) {
	s.acks[id]++
	resp := ""
	if r := s.records[physical]; r != nil {
		resp = r.response
	}
	r := s.records[id]
	if r != nil && !r.acked && !r.dropped {
		r.acked = true
		r.ackTime = s.now
		s.logf("EDGE resolve %s data=%s（第 %d 条 ack）", id, resp, s.acks[id])
		return
	}
	s.logf("EDGE duplicate %s ignored data=%s（第 %d 条 ack）", id, resp, s.acks[id])
}

func (s *sim) handleAckTimeout(id string, attempt int) {
	r := s.records[id]
	if r == nil || r.acked || r.dropped || r.attempt != attempt {
		return
	}
	s.logf("EDGE timeout %s attempt=%d", id, attempt)
	if attempt < s.maxAttempts {
		backoff := s.backoffs[attempt-1]
		s.logf("EDGE schedule retry %s attempt=%d in %s", id, attempt+1, backoff)
		s.push(s.now+backoff, kindRetry, id, attempt+1, "")
		return
	}
	r.failed = true
	s.logf("EDGE final failed %s", id)
}

func (s *sim) run(until time.Duration) {
	for s.events.Len() > 0 {
		e := heap.Pop(&s.events).(*Event)
		if e.at > until {
			return
		}
		s.now = e.at
		switch e.kind {
		case kindPublishStart, kindRetry:
			s.startAttempt(e.id, e.attempt)
		case kindPublishEnd:
			s.logf("EDGE publish end %s attempt=%d", e.id, e.attempt)
		case kindGatewayRecv:
			s.gatewayRecv(e.id)
		case kindGatewayFrame:
			s.gatewayFrame(e.id)
		case kindDeviceResp:
			s.deviceResp(e.physical)
		case kindAckRecv:
			s.ackRecv(e.id, e.physical)
		case kindAckTimeout:
			s.handleAckTimeout(e.id, e.attempt)
		}
	}
}

type scenario struct {
	name         string
	mode         string // single | queue
	interval     time.Duration
	gatewayDelay time.Duration // 网关收到命令 -> 边缘收到回执
	dedupe       bool
	verbose      bool
	payloadA     string
	payloadB     string
	responseA    string
	responseB    string
}

type result struct {
	name      string
	aFirst    bool
	aRetry    bool
	aFailed   bool
	aAttempts int
	bAcks     int
	bDropped  bool
	bAcked    bool
}

func runScenario(sc scenario) result {
	s := newSim(sc)
	if sc.verbose {
		fmt.Printf("== %s ==\n", sc.name)
		fmt.Printf("mode=%s interval=%s gateway_delay=%s dedupe=%v\n\n", sc.mode, sc.interval, sc.gatewayDelay, sc.dedupe)
	}
	payloadA := sc.payloadA
	if payloadA == "" {
		payloadA = `{"device":"C14482010373","data":{"powerstate_3":1}}`
	}
	payloadB := sc.payloadB
	if payloadB == "" {
		payloadB = payloadA
	}
	responseA := sc.responseA
	if responseA == "" {
		responseA = `{"device":"C14482010373","data":{"status":0,"msg":""}}`
	}
	responseB := sc.responseB
	if responseB == "" {
		responseB = responseA
	}
	s.submit("A", payloadA, responseA, 0)
	// 两条命令都入队；dispatcher 发完 A 后等 interval 再发 B。
	s.submit("B", payloadB, responseB, s.publishDur+s.interval)
	s.run(ms(25000))

	r := result{name: sc.name}
	if a := s.records["A"]; a != nil {
		r.aFirst = a.acked && a.published == 1
		r.aRetry = a.published > 1
		r.aFailed = a.failed
		r.aAttempts = a.published
	}
	if b := s.records["B"]; b != nil {
		r.bAcks = s.acks["B"]
		r.bDropped = b.dropped
		r.bAcked = b.acked
	}
	if sc.verbose {
		fmt.Println()
		fmt.Printf("A: first_ack=%v retry=%v failed=%v attempts=%d\n", r.aFirst, r.aRetry, r.aFailed, r.aAttempts)
		fmt.Printf("B: acks=%d dropped=%v acked=%v\n\n", r.bAcks, r.bDropped, r.bAcked)
	}
	return r
}

func printSummary(cases []scenario) {
	fmt.Println("summary")
	fmt.Printf("%-18s %-8s %-8s %-8s %-8s %-8s\n", "scenario", "A_FIRST", "A_RETRY", "A_FAIL", "B_ACKS", "B_DROP")
	for _, sc := range cases {
		r := runScenario(sc)
		fmt.Printf("%-18s %-8v %-8v %-8v %-8d %-8v\n", r.name, r.aFirst, r.aRetry, r.aFailed, r.bAcks, r.bDropped)
	}
}

func main() {
	caseName := flag.String("case", "both", "safe | overwrite | same | both | all")
	flag.Parse()

	const (
		payloadOn  = `{"device":"C14482010373","data":{"powerstate_3":1}}`
		payloadOff = `{"device":"C14482010373","data":{"powerstate_3":0}}`
		respOn     = `{"device":"C14482010373","data":{"status":0,"msg":"on"}}`
		respOff    = `{"device":"C14482010373","data":{"status":0,"msg":"off"}}`
	)

	safe := scenario{
		name:         "safe-different-300-250",
		mode:         "single",
		interval:     ms(300),
		gatewayDelay: ms(250),
		verbose:      true,
		payloadA:     payloadOn,
		payloadB:     payloadOff,
		responseA:    respOn,
		responseB:    respOff,
	}
	overwrite := scenario{
		name:         "overwrite-different-300-383",
		mode:         "single",
		interval:     ms(300),
		gatewayDelay: ms(383),
		verbose:      true,
		payloadA:     payloadOn,
		payloadB:     payloadOff,
		responseA:    respOn,
		responseB:    respOff,
	}
	same := scenario{
		name:         "same-300-383",
		mode:         "single",
		interval:     ms(300),
		gatewayDelay: ms(383),
		verbose:      true,
		payloadA:     payloadOn,
		payloadB:     payloadOn,
		responseA:    respOn,
		responseB:    respOn,
	}

	allCases := []scenario{
		{name: "safe-different-300-250", mode: "single", interval: ms(300), gatewayDelay: ms(250), payloadA: payloadOn, payloadB: payloadOff, responseA: respOn, responseB: respOff},
		{name: "overwrite-different-300-383", mode: "single", interval: ms(300), gatewayDelay: ms(383), payloadA: payloadOn, payloadB: payloadOff, responseA: respOn, responseB: respOff},
		{name: "same-300-383", mode: "single", interval: ms(300), gatewayDelay: ms(383), payloadA: payloadOn, payloadB: payloadOn, responseA: respOn, responseB: respOn},
		{name: "safe-different-500-383", mode: "single", interval: ms(500), gatewayDelay: ms(383), payloadA: payloadOn, payloadB: payloadOff, responseA: respOn, responseB: respOff},
		{name: "queue-different-300-383", mode: "queue", interval: ms(300), gatewayDelay: ms(383), payloadA: payloadOn, payloadB: payloadOff, responseA: respOn, responseB: respOff},
		{name: "dedupe-different-300-383", mode: "single", interval: ms(300), gatewayDelay: ms(383), dedupe: true, payloadA: payloadOn, payloadB: payloadOff, responseA: respOn, responseB: respOff},
	}

	switch *caseName {
	case "safe":
		runScenario(safe)
	case "overwrite":
		runScenario(overwrite)
	case "same":
		runScenario(same)
	case "both":
		runScenario(safe)
		fmt.Println()
		runScenario(overwrite)
		fmt.Println()
		printSummary([]scenario{
			{name: safe.name, mode: safe.mode, interval: safe.interval, gatewayDelay: safe.gatewayDelay, payloadA: safe.payloadA, payloadB: safe.payloadB, responseA: safe.responseA, responseB: safe.responseB},
			{name: overwrite.name, mode: overwrite.mode, interval: overwrite.interval, gatewayDelay: overwrite.gatewayDelay, payloadA: overwrite.payloadA, payloadB: overwrite.payloadB, responseA: overwrite.responseA, responseB: overwrite.responseB},
		})
	case "all":
		runScenario(overwrite)
		fmt.Println()
		printSummary(allCases)
	default:
		fmt.Printf("unknown -case %q; use safe|overwrite|same|both|all\n", *caseName)
	}
}
