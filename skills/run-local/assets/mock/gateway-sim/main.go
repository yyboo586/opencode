// edge-sim 模拟真实 MQTT 网关与子设备，用于 rbEdgeServer 本地联调。
//
// 形态:
//   - gateway 模式: 一个 MQTT 客户端（clientId=网关名）代表网关，内部模拟多个子设备；
//     订阅 v1/gateway/<gw>/attributes 与 /rpc，收到控制报文后按策略回 attributes/response。
//   - direct 模式: 每个直连设备一个 MQTT 客户端（clientId=设备名）。
//
// 行为策略可运行时通过 -admin 的 /behavior 接口切换:
//
//	normal / drop（不回执）/ error（status=1）/ late（延迟到 ack 超时之后）/
//	late-then-drop（首次延迟回执，同 requestId 再次到达丢弃）/
//	single-pending（网关单 pending 覆盖：同设备新命令顶掉旧 pending requestId）。
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	mqtt "github.com/eclipse/paho.mqtt.golang"
)

// command 是网关控制下行报文的公共字段（data 内容与设备 TSL 有关）。
type command struct {
	Device string          `json:"device"`
	ID     string          `json:"id"`
	Data   json.RawMessage `json:"data"`
}

// ackPayload 是网关回执报文，对应 edge data.CommandResponseData。
type ackPayload struct {
	Device string   `json:"device"`
	ID     string   `json:"id"`
	Data   ackState `json:"data"`
}

type ackState struct {
	Status int32  `json:"status"`
	Msg    string `json:"msg"`
}

const (
	modeNormal        = "normal"
	modeDrop          = "drop"
	modeError         = "error"
	modeLate          = "late"
	modeLateThenDrop  = "late-then-drop"
	modeSinglePending = "single-pending"
)

// behavior 是单设备的回执策略。
type behavior struct {
	Mode     string     `json:"mode"`                 // normal/drop/error/late/late-then-drop/single-pending；空=继承全局默认
	DelayMs  int        `json:"delay_ms"`             // 额外延迟（single-pending 下即回执延迟）
	AckCount int        `json:"ack_count,omitempty"`  // 回执发送次数（<=1 按 1 次）
	AckGapMs int        `json:"ack_gap_ms,omitempty"` // 重复回执间隔毫秒（<=0 按默认 50ms）
	Script   []behavior `json:"script,omitempty"`     // 按到达顺序消费的步骤；耗尽后回落设备基础行为
}

type stats struct {
	received    atomic.Int64
	acked       atomic.Int64
	dropped     atomic.Int64
	overwritten atomic.Int64
}

type sim struct {
	broker    string
	gateway   string
	devices   []string
	direct    []string
	defaultBe string
	ackDelay  time.Duration
	lateDelay time.Duration
	heartbeat time.Duration
	ackAsync  bool
	verbose   bool

	gatewayClient mqtt.Client
	directClients map[string]mqtt.Client

	mu        sync.Mutex
	behaviors map[string]behavior
	last      map[string]string
	seen      map[string]struct{} // late-then-drop: 记录已处理过的 requestId
	pending   map[string]string   // single-pending: 每个设备当前挂着的 pending requestId
	scriptIdx map[string]int      // 每设备 script 消费游标；POST /behavior 时重置
	stats     stats

	dataTopic string
	attrTopic string
	respTopic string
	rpcTopic  string
}

func main() {
	log.SetFlags(log.LstdFlags | log.Lmicroseconds)
	broker := flag.String("broker", "127.0.0.1:1883", "MQTT broker 地址")
	gateway := flag.String("gateway", "GW-SIM-01", "网关设备名（gateway 模式的 MQTT clientId）")
	devices := flag.String("devices", "DEV-SIM-01,DEV-SIM-02,DEV-SIM-03", "网关下子设备列表，逗号分隔")
	direct := flag.String("direct", "", "直连设备列表，逗号分隔（每个设备独立 MQTT 连接）")
	ackMode := flag.String("ack-mode", "normal", "默认回执策略: normal/drop/error/late/late-then-drop/single-pending")
	ackDelay := flag.Duration("ack-delay", 30*time.Millisecond, "正常回执延迟")
	lateDelay := flag.Duration("late-delay", 7*time.Second, "late 模式回执延迟")
	report := flag.Duration("report-interval", 0, "周期上报 data 的间隔（0=不上报）")
	heartbeat := flag.Duration("heartbeat", 20*time.Second, "网关/直连设备 event 心跳间隔（0=不发）")
	ackAsync := flag.Bool("ack-async", false, "并发处理回执（每条消息独立 goroutine；模拟快速网关）")
	admin := flag.String("admin", "127.0.0.1:19090", "HTTP 控制面地址（空=不启用）")
	verbose := flag.Bool("verbose", true, "打印收到/发出的报文")
	flag.Parse()

	s := &sim{
		broker:        *broker,
		gateway:       strings.TrimSpace(*gateway),
		devices:       splitCSV(*devices),
		direct:        splitCSV(*direct),
		defaultBe:     strings.ToLower(strings.TrimSpace(*ackMode)),
		ackDelay:      *ackDelay,
		lateDelay:     *lateDelay,
		heartbeat:     *heartbeat,
		ackAsync:      *ackAsync,
		verbose:       *verbose,
		behaviors:     make(map[string]behavior),
		last:          make(map[string]string),
		seen:          make(map[string]struct{}),
		pending:       make(map[string]string),
		scriptIdx:     make(map[string]int),
		directClients: make(map[string]mqtt.Client),
	}
	if s.defaultBe == "" {
		s.defaultBe = "normal"
	}
	s.dataTopic = fmt.Sprintf("v1/gateway/%s/data", s.gateway)
	s.attrTopic = fmt.Sprintf("v1/gateway/%s/attributes", s.gateway)
	s.rpcTopic = fmt.Sprintf("v1/gateway/%s/rpc", s.gateway)
	s.respTopic = fmt.Sprintf("v1/gateway/%s/attributes/response", s.gateway)

	s.connectGateway()
	for _, dev := range s.direct {
		s.connectDirect(dev)
	}

	if *admin != "" {
		go s.serveAdmin(*admin)
	}
	if *report > 0 {
		go s.reportLoop(*report)
	}
	if s.heartbeat > 0 {
		s.publishHeartbeat()
		go s.heartbeatLoop(s.heartbeat)
	}

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop
	s.shutdown()
}

// connectGateway 建立网关连接，并在每次（重）连后订阅控制主题、上报子设备在线。
func (s *sim) connectGateway() {
	opts := mqtt.NewClientOptions().
		AddBroker("tcp://" + s.broker).
		SetClientID(s.gateway).
		SetAutoReconnect(true).
		SetConnectRetry(true).
		SetConnectRetryInterval(2 * time.Second).
		SetMaxReconnectInterval(5 * time.Second).
		SetKeepAlive(30 * time.Second).
		SetCleanSession(true).
		SetOnConnectHandler(func(c mqtt.Client) {
			log.Printf("[sim] gateway connected clientId=%s", s.gateway)
			// 订阅/发布都带 Wait，不能阻塞 paho 的连接回调，否则会拖垮 keepalive。
			go func() {
				s.subscribe(c, []string{s.attrTopic, s.rpcTopic})
				for _, dev := range s.devices {
					s.publishConnect(dev)
				}
				if s.heartbeat > 0 {
					s.publishHeartbeat()
				}
			}()
		}).
		SetConnectionLostHandler(func(_ mqtt.Client, err error) {
			log.Printf("[sim] gateway connection lost: %v", err)
		})
	client := mqtt.NewClient(opts)
	// 先赋值再 Connect：OnConnectHandler 在首次连接时就会用到 s.gatewayClient。
	s.gatewayClient = client
	client.AddRoute(s.attrTopic, s.onControl)
	client.AddRoute(s.rpcTopic, s.onControl)
	tok := client.Connect()
	if !tok.WaitTimeout(10 * time.Second) {
		log.Fatalf("[sim] gateway connect timeout broker=%s", s.broker)
	}
	if err := tok.Error(); err != nil {
		log.Fatalf("[sim] gateway connect failed: %v", err)
	}
}

// connectDirect 为每个直连设备建立独立连接。
func (s *sim) connectDirect(device string) {
	attr := fmt.Sprintf("v1/device/%s/attributes", device)
	resp := fmt.Sprintf("v1/device/%s/attributes/response", device)
	opts := mqtt.NewClientOptions().
		AddBroker("tcp://" + s.broker).
		SetClientID(device).
		SetAutoReconnect(true).
		SetConnectRetry(true).
		SetConnectRetryInterval(2 * time.Second).
		SetMaxReconnectInterval(5 * time.Second).
		SetKeepAlive(30 * time.Second).
		SetCleanSession(true).
		SetOnConnectHandler(func(c mqtt.Client) {
			log.Printf("[sim] direct connected clientId=%s", device)
			go s.subscribe(c, []string{attr})
		})
	client := mqtt.NewClient(opts)
	tok := client.Connect()
	if !tok.WaitTimeout(10*time.Second) || tok.Error() != nil {
		log.Printf("[sim] direct connect failed device=%s err=%v", device, tok.Error())
		return
	}
	client.AddRoute(attr, func(_ mqtt.Client, msg mqtt.Message) {
		s.onControlWithResp(msg, resp)
	})
	s.directClients[device] = client
}

func (s *sim) subscribe(c mqtt.Client, topics []string) {
	for _, topic := range topics {
		tok := c.Subscribe(topic, 1, nil)
		if !tok.WaitTimeout(5*time.Second) || tok.Error() != nil {
			log.Printf("[sim] subscribe failed topic=%s err=%v", topic, tok.Error())
			continue
		}
		log.Printf("[sim] subscribed topic=%s", topic)
	}
}

// onControl 处理网关模式下行；response topic 固定为网关的 attributes/response。
func (s *sim) onControl(_ mqtt.Client, msg mqtt.Message) {
	s.onControlWithResp(msg, s.respTopic)
}

func (s *sim) onControlWithResp(msg mqtt.Message, respTopic string) {
	cmd, err := parseCommand(msg.Payload())
	if err != nil {
		log.Printf("[sim] bad command topic=%s payload=%s err=%v", msg.Topic(), string(msg.Payload()), err)
		return
	}
	s.stats.received.Add(1)
	s.mu.Lock()
	s.last[cmd.Device] = string(msg.Payload())
	be := s.behaviors[cmd.Device]
	if be.Mode == "" {
		be.Mode = s.defaultBe
	}
	be, nextIdx, hasScript := effectiveBehavior(be, s.scriptIdx[cmd.Device])
	if hasScript {
		s.scriptIdx[cmd.Device] = nextIdx
	}
	_, alreadySeen := s.seen[cmd.ID]
	s.seen[cmd.ID] = struct{}{}
	overwritten := false
	if be.Mode == modeSinglePending {
		overwritten = applySinglePending(s.pending, cmd.Device, cmd.ID)
	}
	s.mu.Unlock()
	if overwritten {
		s.stats.overwritten.Add(1)
	}
	if s.verbose {
		log.Printf("[sim] recv device=%s id=%s topic=%s mode=%s payload=%s",
			cmd.Device, cmd.ID, msg.Topic(), be.Mode, string(msg.Payload()))
	}

	if be.Mode == modeSinglePending {
		// 单 pending 覆盖：每条命令独立 goroutine 延迟后按当前槽位回执，
		// 避免回调阻塞导致第二条命令进不了覆盖窗口。
		go s.ackSinglePending(cmd, respTopic, be)
		return
	}
	if s.ackAsync {
		// 回调里不做 sleep/publish；每条命令独立回执，模拟能并发处理多条命令的网关。
		go s.ackControl(cmd, respTopic, be, alreadySeen)
		return
	}
	s.ackControl(cmd, respTopic, be, alreadySeen)
}

// ackControl 按策略延迟并发布回执；ackAsync 时由独立 goroutine 调用。
func (s *sim) ackControl(cmd command, respTopic string, be behavior, alreadySeen bool) {
	lateDelay := s.lateDelay
	if be.DelayMs > 0 {
		lateDelay = time.Duration(be.DelayMs) * time.Millisecond
	}

	switch be.Mode {
	case modeDrop:
		s.stats.dropped.Add(1)
		return
	case modeLate:
		time.Sleep(lateDelay)
	case modeLateThenDrop:
		// 只对首次发布延迟回执；同 requestId 再次到达直接丢弃。
		// 新语义下 ACK 超时不自动重试，该模式用于观察迟到/重复回执只记日志的行为。
		if alreadySeen {
			s.stats.dropped.Add(1)
			return
		}
		time.Sleep(lateDelay)
	default:
		if d := time.Duration(be.DelayMs) * time.Millisecond; d > 0 {
			time.Sleep(d)
		} else if s.ackDelay > 0 {
			time.Sleep(s.ackDelay)
		}
	}

	status := int32(0)
	ackMsg := ""
	if be.Mode == modeError {
		status = 1
		ackMsg = "simulated gateway error"
	}
	s.publishAckRepeats(cmd.Device, cmd.ID, status, ackMsg, respTopic, be)
}

// ackSinglePending 延迟后按网关当前 pending 槽里的 requestId 发布回执。
// 槽位若在延迟期间被同设备新命令覆盖，旧命令的响应会贴到新 requestId 上（A 无回执、B 双回执）。
func (s *sim) ackSinglePending(cmd command, respTopic string, be behavior) {
	if delay := ackDelayFor(be, s.ackDelay); delay > 0 {
		time.Sleep(delay)
	}
	s.mu.Lock()
	ackID := currentPending(s.pending, cmd.Device, cmd.ID)
	completeSinglePending(s.pending, cmd.Device, cmd.ID)
	s.mu.Unlock()
	if ackID != cmd.ID {
		log.Printf("[sim] single-pending overwritten device=%s original=%s ack_id=%s",
			cmd.Device, cmd.ID, ackID)
	}
	s.publishAckRepeats(cmd.Device, ackID, 0, "", respTopic, be)
}

// publishAck 发布一条网关回执；失败只记日志（模拟侧可观测即可）。
func (s *sim) publishAck(device, id string, status int32, msg, respTopic string) {
	payload, err := json.Marshal(ackPayload{
		Device: device,
		ID:     id,
		Data:   ackState{Status: status, Msg: msg},
	})
	if err != nil {
		log.Printf("[sim] ack marshal failed device=%s id=%s err=%v", device, id, err)
		return
	}
	pub := s.clientFor(device).Publish(respTopic, 1, false, payload)
	if !pub.WaitTimeout(5*time.Second) || pub.Error() != nil {
		log.Printf("[sim] ack publish failed device=%s id=%s err=%v", device, id, pub.Error())
		return
	}
	s.stats.acked.Add(1)
	if s.verbose {
		log.Printf("[sim] ack device=%s id=%s status=%d topic=%s", device, id, status, respTopic)
	}
}

// clientFor 选择发布回执的客户端：直连设备走自己的连接，其余走网关连接。
func (s *sim) clientFor(device string) mqtt.Client {
	if c, ok := s.directClients[device]; ok {
		return c
	}
	if s.gatewayClient == nil {
		log.Fatalf("[sim] gateway client not connected")
	}
	return s.gatewayClient
}

// publishConnect 上报子设备在线（topic 使用网关 clientId，payload 带子设备名）。
func (s *sim) publishConnect(device string) {
	topic := fmt.Sprintf("v1/gateway/%s/connect", s.gateway)
	payload, _ := json.Marshal(map[string]string{"device": device})
	tok := s.gatewayClient.Publish(topic, 1, false, payload)
	if !tok.WaitTimeout(5*time.Second) || tok.Error() != nil {
		log.Printf("[sim] connect publish failed device=%s err=%v", device, tok.Error())
		return
	}
	log.Printf("[sim] online device=%s", device)
}

// publishData 上报一条子设备数据（真实数据链: exhook → storage → endpoint）。
func (s *sim) publishData(device string, seq int) {
	payload, _ := json.Marshal(map[string]any{
		"device": device,
		"seq":    seq,
		"attributes": map[string]any{
			"temperature": 20 + float64(seq%100)/10,
			"switch":      1,
		},
	})
	tok := s.gatewayClient.Publish(s.dataTopic, 1, false, payload)
	if !tok.WaitTimeout(5*time.Second) || tok.Error() != nil {
		log.Printf("[sim] data publish failed device=%s err=%v", device, tok.Error())
	}
}

// publishHeartbeat 发送 event 心跳；网关/直连设备的 LastOnlineTime 依赖该事件刷新，
// 否则 heartbeat 检查会把设备判离线（connect 事件只置在线状态）。
func (s *sim) publishHeartbeat() {
	s.publishEventHeartbeat(s.gateway, fmt.Sprintf("v1/gateway/%s/event", s.gateway))
	for _, dev := range s.direct {
		s.publishEventHeartbeat(dev, fmt.Sprintf("v1/device/%s/event", dev))
	}
}

func (s *sim) publishEventHeartbeat(device, topic string) {
	payload, _ := json.Marshal(map[string]any{
		"device": device,
		"attributes": map[string]string{
			"version": "1.0",
			"heart":   "ping",
		},
	})
	tok := s.clientFor(device).Publish(topic, 1, false, payload)
	if !tok.WaitTimeout(5*time.Second) || tok.Error() != nil {
		log.Printf("[sim] heartbeat failed device=%s err=%v", device, tok.Error())
	}
}

func (s *sim) heartbeatLoop(interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for range ticker.C {
		s.publishHeartbeat()
	}
}

func (s *sim) reportLoop(interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	seq := 0
	for range ticker.C {
		seq++
		for _, dev := range s.devices {
			s.publishData(dev, seq)
		}
	}
}

// serveAdmin 提供运行时控制面，便于场景脚本切换回执策略。
func (s *sim) serveAdmin(addr string) {
	mux := http.NewServeMux()
	mux.HandleFunc("/stats", func(w http.ResponseWriter, _ *http.Request) {
		s.mu.Lock()
		last := make(map[string]string, len(s.last))
		for k, v := range s.last {
			last[k] = v
		}
		s.mu.Unlock()
		writeJSON(w, map[string]any{
			"received":    s.stats.received.Load(),
			"acked":       s.stats.acked.Load(),
			"dropped":     s.stats.dropped.Load(),
			"overwritten": s.stats.overwritten.Load(),
			"last":        last,
		})
	})
	mux.HandleFunc("/behavior", func(w http.ResponseWriter, r *http.Request) {
		var req behavior
		var device string
		if r.Method == http.MethodPost {
			var body struct {
				Device string `json:"device"`
				behavior
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			device, req = body.Device, body.behavior
			if device == "" {
				http.Error(w, "device required", http.StatusBadRequest)
				return
			}
			s.mu.Lock()
			s.behaviors[device] = req
			s.scriptIdx[device] = 0
			s.mu.Unlock()
		} else {
			device = r.URL.Query().Get("device")
			s.mu.Lock()
			req = s.behaviors[device]
			s.mu.Unlock()
		}
		writeJSON(w, map[string]any{"device": device, "behavior": req})
	})
	mux.HandleFunc("/online", func(w http.ResponseWriter, _ *http.Request) {
		for _, dev := range s.devices {
			s.publishConnect(dev)
		}
		writeJSON(w, map[string]any{"online": s.devices})
	})
	mux.HandleFunc("/report", func(w http.ResponseWriter, _ *http.Request) {
		for i, dev := range s.devices {
			s.publishData(dev, i+1)
		}
		writeJSON(w, map[string]any{"reported": s.devices})
	})
	log.Printf("[sim] admin listening on %s", addr)
	if err := http.ListenAndServe(addr, mux); err != nil {
		log.Printf("[sim] admin stopped: %v", err)
	}
}

func (s *sim) shutdown() {
	for _, dev := range s.devices {
		topic := fmt.Sprintf("v1/gateway/%s/disconnect", s.gateway)
		payload, _ := json.Marshal(map[string]string{"device": dev})
		_ = s.gatewayClient.Publish(topic, 1, false, payload).Error()
	}
	time.Sleep(100 * time.Millisecond)
	if s.gatewayClient != nil {
		s.gatewayClient.Disconnect(250)
	}
	for _, c := range s.directClients {
		c.Disconnect(250)
	}
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func splitCSV(v string) []string {
	out := make([]string, 0)
	for _, item := range strings.Split(v, ",") {
		if item = strings.TrimSpace(item); item != "" {
			out = append(out, item)
		}
	}
	return out
}

// parseCommand 解析控制报文并校验必填字段 device/id。
func parseCommand(payload []byte) (command, error) {
	var cmd command
	if err := json.Unmarshal(payload, &cmd); err != nil {
		return command{}, fmt.Errorf("unmarshal command: %w", err)
	}
	if cmd.Device == "" || cmd.ID == "" {
		return command{}, errors.New("command missing device/id")
	}
	return cmd, nil
}

// applySinglePending 模拟网关单 pending 槽：同设备新命令覆盖当前槽位，
// 返回是否覆盖了另一条未回执命令（prev 非空且与本次 requestId 不同）。
func applySinglePending(pending map[string]string, device, requestID string) bool {
	prev := pending[device]
	pending[device] = requestID
	return prev != "" && prev != requestID
}

// currentPending 返回 single-pending 模式下延迟回执应贴的 requestId：
// 取该设备当前 pending 槽位，槽位为空时回退本次命令 id。
func currentPending(pending map[string]string, device, fallback string) string {
	if id := pending[device]; id != "" {
		return id
	}
	return fallback
}

// completeSinglePending 在自身回执发出后释放 pending 槽位：
// 仅当槽位仍是本次 requestId 时删除，被覆盖命令的延迟回执不会误清新槽位。
func completeSinglePending(pending map[string]string, device, requestID string) {
	if pending[device] == requestID {
		delete(pending, device)
	}
}

// ackDelayFor 返回回执延迟：behavior.DelayMs 优先，否则用默认 ackDelay。
// effectiveBehavior 返回本次命令实际使用的行为；script 未耗尽时按游标取下一步并返回新游标。
// 步骤中未显式设置的 Mode/DelayMs/AckCount/AckGapMs 回落设备基础行为；耗尽后回落基础行为。
func effectiveBehavior(base behavior, idx int) (behavior, int, bool) {
	if len(base.Script) == 0 || idx >= len(base.Script) {
		base.Script = nil
		return base, idx, false
	}
	step := base.Script[idx]
	out := base
	out.Script = nil
	if step.Mode != "" {
		out.Mode = step.Mode
	}
	if step.DelayMs > 0 {
		out.DelayMs = step.DelayMs
	}
	if step.AckCount > 0 {
		out.AckCount = step.AckCount
	}
	if step.AckGapMs > 0 {
		out.AckGapMs = step.AckGapMs
	}
	return out, idx + 1, true
}

// ackRepeats 返回单条回执的发送次数与重复间隔：AckCount<=1 按 1 次；AckGapMs<=0 按默认 50ms。
func ackRepeats(be behavior) (int, time.Duration) {
	count := be.AckCount
	if count <= 1 {
		count = 1
	}
	gapMs := be.AckGapMs
	if gapMs <= 0 {
		gapMs = 50
	}
	return count, time.Duration(gapMs) * time.Millisecond
}

// publishAckRepeats 按 behavior 的 ack_count/ack_gap_ms 发布一次或多次回执。
func (s *sim) publishAckRepeats(device, id string, status int32, msg, respTopic string, be behavior) {
	count, gap := ackRepeats(be)
	for i := 0; i < count; i++ {
		if i > 0 {
			time.Sleep(gap)
		}
		s.publishAck(device, id, status, msg, respTopic)
	}
}

func ackDelayFor(be behavior, defaultDelay time.Duration) time.Duration {
	if be.DelayMs > 0 {
		return time.Duration(be.DelayMs) * time.Millisecond
	}
	return defaultDelay
}
