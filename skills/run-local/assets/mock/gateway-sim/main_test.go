package main

import (
	"testing"
	"time"
)

func TestSplitCSV(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want []string
	}{
		{"空串", "", nil},
		{"单值", "DEV-SIM-01", []string{"DEV-SIM-01"}},
		{"多值去空白", " DEV-SIM-01 , DEV-SIM-02 , ", []string{"DEV-SIM-01", "DEV-SIM-02"}},
		{"连续逗号跳过空项", "a,,b", []string{"a", "b"}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := splitCSV(tc.in)
			if len(got) != len(tc.want) {
				t.Fatalf("splitCSV(%q) = %v; want %v", tc.in, got, tc.want)
			}
			for i := range got {
				if got[i] != tc.want[i] {
					t.Errorf("splitCSV(%q)[%d] = %q; want %q", tc.in, i, got[i], tc.want[i])
				}
			}
		})
	}
}

func TestParseCommand(t *testing.T) {
	cases := []struct {
		name       string
		payload    string
		wantDevice string
		wantID     string
		wantErr    bool
	}{
		{
			name:       "合法报文",
			payload:    `{"device":"DEV-SIM-01","id":"req-1","data":{"switch":1}}`,
			wantDevice: "DEV-SIM-01",
			wantID:     "req-1",
		},
		{"非法 JSON", `not-json`, "", "", true},
		{"缺少 device", `{"id":"req-1","data":{}}`, "", "", true},
		{"缺少 id", `{"device":"DEV-SIM-01","data":{}}`, "", "", true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cmd, err := parseCommand([]byte(tc.payload))
			if tc.wantErr {
				if err == nil {
					t.Fatalf("parseCommand(%q) err = nil; want error", tc.payload)
				}
				return
			}
			if err != nil {
				t.Fatalf("parseCommand(%q) err = %v; want nil", tc.payload, err)
			}
			if cmd.Device != tc.wantDevice || cmd.ID != tc.wantID {
				t.Errorf("parseCommand(%q) = device %q id %q; want device %q id %q",
					tc.payload, cmd.Device, cmd.ID, tc.wantDevice, tc.wantID)
			}
		})
	}
}

func TestApplySinglePending(t *testing.T) {
	pending := map[string]string{}

	if overwritten := applySinglePending(pending, "DEV-SIM-01", "A"); overwritten {
		t.Fatal("首个命令不应算覆盖")
	}
	if pending["DEV-SIM-01"] != "A" {
		t.Fatalf("pending[DEV-SIM-01] = %q; want A", pending["DEV-SIM-01"])
	}

	// 同设备在 A 未回执时再来 B：B 覆盖 A 的 pending 槽。
	if overwritten := applySinglePending(pending, "DEV-SIM-01", "B"); !overwritten {
		t.Fatal("同设备第二条命令应判定为覆盖")
	}
	if pending["DEV-SIM-01"] != "B" {
		t.Fatalf("pending[DEV-SIM-01] = %q; want B", pending["DEV-SIM-01"])
	}

	// 相同 requestId 重复到达不算覆盖。
	if overwritten := applySinglePending(pending, "DEV-SIM-01", "B"); overwritten {
		t.Fatal("相同 requestId 重复不应算覆盖")
	}

	// 不同设备互不影响。
	if overwritten := applySinglePending(pending, "DEV-SIM-02", "C"); overwritten {
		t.Fatal("不同设备的首个命令不应算覆盖")
	}
	if pending["DEV-SIM-01"] != "B" || pending["DEV-SIM-02"] != "C" {
		t.Fatalf("pending = %v; want DEV-SIM-01=B DEV-SIM-02=C", pending)
	}
}

func TestCurrentPending(t *testing.T) {
	pending := map[string]string{"DEV-SIM-01": "B"}

	// A 的延迟回执在 B 到达后发出：读到当前槽位 B（A 的响应贴到 B 上）。
	if got := currentPending(pending, "DEV-SIM-01", "A"); got != "B" {
		t.Errorf("currentPending(DEV-SIM-01, A) = %q; want B", got)
	}
	// 槽位为空时回退本次命令 id。
	if got := currentPending(pending, "DEV-SIM-02", "C"); got != "C" {
		t.Errorf("currentPending(DEV-SIM-02, C) = %q; want C", got)
	}
}

// TestSinglePendingOverwrite 复现网关单 pending 覆盖：
// 同设备 A 未回执时 B 到达，A 的响应被贴成 B，B 的响应也贴成 B（A 无回执、B 双回执）。
func TestSinglePendingOverwrite(t *testing.T) {
	pending := map[string]string{}
	applySinglePending(pending, "DEV-SIM-01", "A")
	applySinglePending(pending, "DEV-SIM-01", "B")

	ackIDs := []string{
		currentPending(pending, "DEV-SIM-01", "A"), // A 延迟到期时发出的回执
		currentPending(pending, "DEV-SIM-01", "B"), // B 延迟到期时发出的回执
	}
	for i, got := range ackIDs {
		if got != "B" {
			t.Errorf("ack[%d] id = %q; want B（覆盖后两条回执都贴 B）", i, got)
		}
	}
}

func TestCompleteSinglePending(t *testing.T) {
	pending := map[string]string{"DEV-SIM-01": "B"}

	// 被覆盖的 A 回执不清 B 的槽位。
	completeSinglePending(pending, "DEV-SIM-01", "A")
	if pending["DEV-SIM-01"] != "B" {
		t.Fatalf("被覆盖 A 不应清掉 B 的槽位: %q", pending["DEV-SIM-01"])
	}

	// 自身回执后释放槽位。
	completeSinglePending(pending, "DEV-SIM-01", "B")
	if _, ok := pending["DEV-SIM-01"]; ok {
		t.Fatalf("B 自身回执后应释放槽位: %v", pending)
	}

	// 槽位为空时 no-op。
	completeSinglePending(pending, "DEV-SIM-01", "C")
	if len(pending) != 0 {
		t.Fatalf("空槽位不应写入: %v", pending)
	}
}

// TestSinglePendingSerialNotOverwritten 串行（不重叠）流程：A 回执后释放槽位，B 不算覆盖。
func TestSinglePendingSerialNotOverwritten(t *testing.T) {
	pending := map[string]string{}
	if applySinglePending(pending, "DEV-SIM-01", "A") {
		t.Fatal("首个命令不应算覆盖")
	}
	ackA := currentPending(pending, "DEV-SIM-01", "A")
	completeSinglePending(pending, "DEV-SIM-01", "A")
	if ackA != "A" {
		t.Fatalf("A ack id = %q; want A", ackA)
	}
	if applySinglePending(pending, "DEV-SIM-01", "B") {
		t.Fatal("A 已回执释放槽位，B 不应算覆盖")
	}
	ackB := currentPending(pending, "DEV-SIM-01", "B")
	completeSinglePending(pending, "DEV-SIM-01", "B")
	if ackB != "B" {
		t.Fatalf("B ack id = %q; want B", ackB)
	}
}

func TestEffectiveBehavior(t *testing.T) {
	base := behavior{
		Mode: "normal",
		Script: []behavior{
			{Mode: "drop"},
			{DelayMs: 230, AckCount: 2, AckGapMs: 80},
			{Mode: "error"},
		},
	}

	got, next, has := effectiveBehavior(base, 0)
	if !has || next != 1 || got.Mode != "drop" || got.Script != nil {
		t.Fatalf("step0 = %+v next=%d has=%t; want drop/1/true", got, next, has)
	}
	got, next, has = effectiveBehavior(base, 1)
	if !has || next != 2 || got.Mode != "normal" || got.DelayMs != 230 || got.AckCount != 2 || got.AckGapMs != 80 {
		t.Fatalf("step1 = %+v next=%d has=%t; want inherit normal/delay230/ack2/gap80", got, next, has)
	}
	got, next, has = effectiveBehavior(base, 2)
	if !has || next != 3 || got.Mode != "error" {
		t.Fatalf("step2 = %+v next=%d has=%t; want error/3/true", got, next, has)
	}
	got, next, has = effectiveBehavior(base, 3)
	if has || next != 3 || got.Mode != "normal" || got.Script != nil {
		t.Fatalf("exhausted = %+v next=%d has=%t; want base normal/no-script/false", got, next, has)
	}
	got, next, has = effectiveBehavior(behavior{Mode: "normal"}, 0)
	if has || next != 0 || got.Mode != "normal" {
		t.Fatalf("no script = %+v next=%d has=%t", got, next, has)
	}
}

func TestAckRepeats(t *testing.T) {
	cases := []struct {
		name string
		be   behavior
		want int
		gap  time.Duration
	}{
		{"默认一次", behavior{}, 1, 50 * time.Millisecond},
		{"两次间隔80ms", behavior{AckCount: 2, AckGapMs: 80}, 2, 80 * time.Millisecond},
		{"三次默认间隔", behavior{AckCount: 3}, 3, 50 * time.Millisecond},
		{"负值兜底", behavior{AckCount: -1, AckGapMs: -5}, 1, 50 * time.Millisecond},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			n, gap := ackRepeats(tc.be)
			if n != tc.want || gap != tc.gap {
				t.Errorf("ackRepeats(%+v) = (%d,%v); want (%d,%v)", tc.be, n, gap, tc.want, tc.gap)
			}
		})
	}
}

func TestAckDelayFor(t *testing.T) {
	cases := []struct {
		name string
		be   behavior
		def  time.Duration
		want time.Duration
	}{
		{"DelayMs 优先", behavior{DelayMs: 383}, 30 * time.Millisecond, 383 * time.Millisecond},
		{"未配 DelayMs 用默认", behavior{}, 30 * time.Millisecond, 30 * time.Millisecond},
		{"负 DelayMs 按默认", behavior{DelayMs: -1}, 50 * time.Millisecond, 50 * time.Millisecond},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ackDelayFor(tc.be, tc.def); got != tc.want {
				t.Errorf("ackDelayFor(%+v, %v) = %v; want %v", tc.be, tc.def, got, tc.want)
			}
		})
	}
}
