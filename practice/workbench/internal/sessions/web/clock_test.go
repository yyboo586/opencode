package web_test

import "time"

// fixedClock implements web.Clock without pulling the board package into
// these tests. Existing tests use realTestClock; usage-scope tests pin the
// day so message timestamps and calendar bounds agree.
type fixedClock struct {
	now   int64
	today string
	start int64
	end   int64
}

func (c fixedClock) NowMilli() int64 { return c.now }

func (c fixedClock) Today() string { return c.today }

func (c fixedClock) Bounds(day string) (int64, int64, error) { return c.start, c.end, nil }

func realTestClock() fixedClock {
	now := time.Now()
	start := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()).UnixMilli()
	return fixedClock{
		now:   now.UnixMilli(),
		today: now.Format("2006-01-02"),
		start: start,
		end:   start + 24*60*60*1000,
	}
}
