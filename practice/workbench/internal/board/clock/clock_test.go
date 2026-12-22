package clock_test

import (
	"testing"

	"workbench/internal/board/clock"
)

// 2026-10-23T00:00:00+08:00 == 2026-10-22T16:00:00Z
const (
	dayStartMS = int64(1792684800000)
	oneDayMS   = int64(86400000)
)

func fixed(ms int64) *clock.Clock {
	return clock.NewFunc(func() int64 { return ms })
}

// 上海日历日的边界：UTC 16:00 才是当地的 0 点。
// 这是整个应用最容易错的一处，所以逐毫秒卡边界。
func TestDay_ShanghaiBoundary(t *testing.T) {
	cases := []struct {
		name string
		ms   int64
		want string
	}{
		{"当地零点整属于当天", dayStartMS, "2026-10-23"},
		{"当地零点前 1 毫秒属于前一天", dayStartMS - 1, "2026-10-22"},
		{"当地零点后 1 毫秒属于当天", dayStartMS + 1, "2026-10-23"},
		{"当地 10:00", dayStartMS + 10*3600*1000, "2026-10-23"},
		{"当地 23:59:59.999 仍是当天", dayStartMS + oneDayMS - 1, "2026-10-23"},
		{"次日零点整进入新的一天", dayStartMS + oneDayMS, "2026-10-24"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := fixed(tc.ms).Day(tc.ms); got != tc.want {
				t.Errorf("Day(%d) = %q; want %q", tc.ms, got, tc.want)
			}
		})
	}
}

func TestBounds_ReturnsLocalDayRange(t *testing.T) {
	start, end, err := fixed(0).Bounds("2026-10-23")
	if err != nil {
		t.Fatalf("Bounds 返回错误: %v", err)
	}
	if start != dayStartMS {
		t.Errorf("start = %d; want %d", start, dayStartMS)
	}
	if end != dayStartMS+oneDayMS {
		t.Errorf("end = %d; want %d", end, dayStartMS+oneDayMS)
	}
}

func TestBounds_跨月(t *testing.T) {
	start, end, err := fixed(0).Bounds("2026-10-31")
	if err != nil {
		t.Fatalf("Bounds 返回错误: %v", err)
	}
	if end-start != oneDayMS {
		t.Errorf("区间长度 = %d; want %d", end-start, oneDayMS)
	}
	if got := fixed(0).Day(end); got != "2026-11-01" {
		t.Errorf("区间右端落在 %q; want 2026-11-01", got)
	}
}

func TestBounds_RejectsInvalidDay(t *testing.T) {
	cases := []string{"", "2026-13-01", "2026-1-1", "20261023", "2026-02-30"}
	for _, day := range cases {
		t.Run(day, func(t *testing.T) {
			if _, _, err := fixed(0).Bounds(day); err == nil {
				t.Errorf("Bounds(%q) 未返回错误", day)
			}
		})
	}
}

func TestHeader_包含月日与中文星期(t *testing.T) {
	got, err := fixed(dayStartMS).Header("2026-10-23")
	if err != nil {
		t.Fatalf("Header 返回错误: %v", err)
	}
	if want := "10/23 周五"; got != want {
		t.Errorf("Header = %q; want %q", got, want)
	}
}

func TestDaysBetween_按日历日相减(t *testing.T) {
	cases := []struct {
		name     string
		from, to string
		want     int
	}{
		{"同一天为 0", "2026-10-23", "2026-10-23", 0},
		{"相邻一天为 1", "2026-10-22", "2026-10-23", 1},
		{"跨月", "2026-09-30", "2026-10-01", 1},
		{"反向为负", "2026-10-23", "2026-10-22", -1},
		{"跨年", "2026-12-31", "2027-01-01", 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := fixed(0).DaysBetween(tc.from, tc.to)
			if err != nil {
				t.Fatalf("DaysBetween 返回错误: %v", err)
			}
			if got != tc.want {
				t.Errorf("DaysBetween(%q, %q) = %d; want %d", tc.from, tc.to, got, tc.want)
			}
		})
	}
}

func TestDaysBetween_非法日期返回错误(t *testing.T) {
	if _, err := fixed(0).DaysBetween("2026-10-23", "bad"); err == nil {
		t.Error("非法 to 未返回错误")
	}
	if _, err := fixed(0).DaysBetween("bad", "2026-10-23"); err == nil {
		t.Error("非法 from 未返回错误")
	}
}
