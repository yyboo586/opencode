// Package model 定义 span / summary 的内存形态与确定性数据生成。
package model

import "fmt"

// Span 对应 rb_trace 一行（22 列）。
type Span struct {
	ID         int64
	Timestamp  int64 // span end 毫秒（分区键，rbrule exporter 语义）
	TenantID   string
	UserID     string
	TraceID    string
	SpanID     string
	ParentID   string
	Name       string
	Status     int16
	StartNs    int64
	EndNs      int64
	CostNs     int64
	TimeoutMs  int64
	Operation  string
	ResType    string
	ResID      string
	StateFrom  string
	StateTo    string
	ErrorCode  string
	HTTPMethod string
	HTTPStatus int32
	HTTPRoute  string
}

// Summary 对应 rb_trace_summary 一行。
type Summary struct {
	TraceID  string
	StartNs  int64
	EndNs    int64
	RootTsMs *int64 // nil = 本批没有根 span
}

// E2E 返回 end-start。
func (s Summary) E2E() int64 { return s.EndNs - s.StartNs }

// TraceID 生成 36 字符的确定性 trace id（t 唯一则 id 唯一）。
func TraceID(t int64) string {
	return uuidLike(t, t*0x9E3779B1)
}

// SpanID 生成 36 字符的确定性 span id（t,i 唯一则 id 唯一）。
func SpanID(t int64, i int) string {
	return uuidLike(t*5+int64(i)+1, (t*5+int64(i)+1)*0x85EBCA77)
}

func uuidLike(a, b int64) string {
	h := fmt.Sprintf("%016x%016x", uint64(a), uint64(b))
	return h[0:8] + "-" + h[8:12] + "-4" + h[13:16] + "-8" + h[17:20] + "-" + h[20:32]
}

// DayMs 是一天的毫秒数。
const DayMs = int64(86_400_000)

// GenTrace 生成第 t 条 trace 的 5 个 span。
//
// 形态与 SQL 侧生成器一致（按天顺序）：
//
//	day  = (t-1) / perDay
//	slot = (t-1) % perDay
//	start = baseMs + day*86400000 + slot*(86400000/perDay)
//
// 根 span 覆盖整条链，子 span 落在根区间内；t%5==0 的 trace 第 5 个 span
// 为异步晚到 span，end 超出根 end 20%。
func GenTrace(t int64, baseMs, perDay int64) []Span {
	return GenTraceAt(t, t, baseMs, perDay)
}

// GenTraceAt 与 GenTrace 相同，但时间位置用 tsIndex 计算（t 只用于生成 id）。
// 写入吞吐测试用 offset 跳过已有序号时，靠它把时间固定在目标日。
func GenTraceAt(t, tsIndex int64, baseMs, perDay int64) []Span {
	if perDay <= 0 {
		perDay = 1
	}
	if tsIndex <= 0 {
		tsIndex = 1
	}
	day := (tsIndex - 1) / perDay
	slot := (tsIndex - 1) % perDay
	startMs := baseMs + day*DayMs + slot*(DayMs/perDay)
	startNs := startMs * 1_000_000
	dur := DurationNs(t)
	rootEnd := startNs + dur

	tid := TraceID(t)
	spans := make([]Span, 0, 5)
	for i := 0; i < 5; i++ {
		var s, e int64
		parent := ""
		name := "child"
		switch i {
		case 0:
			s, e, name = startNs, rootEnd, "root"
		default:
			parent = SpanID(t, 0)
			s = startNs + dur*int64(10+10*i)/100
			e = s + dur/10
		}
		if i == 4 && t%5 == 0 {
			e = rootEnd + dur/5
		}
		spans = append(spans, Span{
			ID:         (t-1)*5 + int64(i) + 1,
			Timestamp:  e / 1_000_000,
			TenantID:   "tenant-bench",
			UserID:     fmt.Sprintf("user-%03d", t%200),
			TraceID:    tid,
			SpanID:     SpanID(t, i),
			ParentID:   parent,
			Name:       name,
			Status:     int16(1 + t%3),
			StartNs:    s,
			EndNs:      e,
			CostNs:     e - s,
			Operation:  fmt.Sprintf("op-%02d", t%20),
			ResType:    "device",
			ResID:      fmt.Sprintf("dev-%05d", t%5000),
			StateFrom:  "online",
			StateTo:    "online",
			HTTPMethod: "POST",
			HTTPStatus: 200,
			HTTPRoute:  "/api/v1/bench",
		})
	}
	return spans
}

// DurationNs 生成 1ms ~ 1s 的重尾时长（r^2/1000，r = t*2654435761 % 1e6）。
func DurationNs(t int64) int64 {
	r := (t * 2654435761) % 1000000
	return 1_000_000 + r*r/1000
}

// Merge 把一个批次内的 span 按 trace_id 合并成 summary（同批同 trace 只出一行）。
func Merge(spans []Span) []Summary {
	idx := make(map[string]int, len(spans)/5+1)
	out := make([]Summary, 0, len(spans)/5+1)
	for _, s := range spans {
		i, ok := idx[s.TraceID]
		if !ok {
			idx[s.TraceID] = len(out)
			sum := Summary{TraceID: s.TraceID, StartNs: s.StartNs, EndNs: s.EndNs}
			if s.ParentID == "" {
				ts := s.Timestamp
				sum.RootTsMs = &ts
			}
			out = append(out, sum)
			continue
		}
		if s.StartNs < out[i].StartNs {
			out[i].StartNs = s.StartNs
		}
		if s.EndNs > out[i].EndNs {
			out[i].EndNs = s.EndNs
		}
		if s.ParentID == "" && out[i].RootTsMs == nil {
			ts := s.Timestamp
			out[i].RootTsMs = &ts
		}
	}
	return out
}
