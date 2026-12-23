// Package clock 是应用里唯一的时间来源。
//
// 两条约定：
//   - 时间戳一律 UTC epoch 毫秒（int64），数据库也只存这个数。
//   - "今天"一律指上海日历日，用固定 +8 时区换算。
//
// 不调 time.LoadLocation("Asia/Shanghai")：1991 年后上海无夏令时，固定 +8 与
// 时区库完全等价，而且不依赖镜像里的 tzdata（精简镜像不会再挂一次）。
package clock

import (
	"errors"
	"fmt"
	"time"
)

// DayLayout 是日历日在 API 与数据库里的字符串形态。
const DayLayout = "2006-01-02"

// ErrBadDay 表示日历日字符串不合法。API 层据此回 400 而不是 500。
var ErrBadDay = errors.New("日期非法")

var shanghai = time.FixedZone("Asia/Shanghai", 8*60*60)

// Clock 封装"取当前时间"与"时间戳 ↔ 上海日历日"的换算。
// now 可注入，测试用 NewFixed 冻结时间。
type Clock struct {
	now func() int64
}

// New 返回跟随系统时钟的 Clock。
func New() *Clock {
	return &Clock{now: func() int64 { return time.Now().UnixMilli() }}
}

// NewFixed 返回时间冻结在 ms 的 Clock，仅用于测试。
func NewFixed(ms int64) *Clock {
	return &Clock{now: func() int64 { return ms }}
}

// NewFunc 用外部函数作时间来源。测试里配合可变的闭包变量推进时间，
// 无需给生产代码加 Set 之类的测试专用方法。
func NewFunc(fn func() int64) *Clock {
	return &Clock{now: fn}
}

// NowMilli 返回当前时刻的 UTC epoch 毫秒。
func (c *Clock) NowMilli() int64 { return c.now() }

// Today 返回当前上海日历日，形如 2026-10-23。
func (c *Clock) Today() string { return c.Day(c.now()) }

// Day 把 UTC 毫秒转成它所属的上海日历日。
func (c *Clock) Day(ms int64) string {
	return time.UnixMilli(ms).In(shanghai).Format(DayLayout)
}

// Bounds 返回某个上海日历日的左闭右开区间 [start, end)，单位 UTC 毫秒。
// day 非法时返回错误（API 层据此回 400）。
func (c *Clock) Bounds(day string) (start, end int64, err error) {
	t, err := parseDay(day)
	if err != nil {
		return 0, 0, err
	}
	return t.UnixMilli(), t.AddDate(0, 0, 1).UnixMilli(), nil
}

// Header 返回日报表头，形如 "10/23 周五"。
func (c *Clock) Header(day string) (string, error) {
	t, err := parseDay(day)
	if err != nil {
		return "", err
	}
	week := [...]string{"周日", "周一", "周二", "周三", "周四", "周五", "周六"}
	return fmt.Sprintf("%d/%d %s", int(t.Month()), t.Day(), week[t.Weekday()]), nil
}

// DaysBetween 返回两个上海日历日之间的整天差（to - from）。
// 两个入参都是当地 0 点，因此差值必然是 24h 的整数倍，不受夏令时影响。
func (c *Clock) DaysBetween(from, to string) (int, error) {
	a, err := parseDay(from)
	if err != nil {
		return 0, err
	}
	b, err := parseDay(to)
	if err != nil {
		return 0, err
	}
	return int(b.Sub(a).Hours() / 24), nil
}

func parseDay(day string) (time.Time, error) {
	t, err := time.ParseInLocation(DayLayout, day, shanghai)
	if err != nil {
		return time.Time{}, fmt.Errorf("%w: %q，要求 %s", ErrBadDay, day, DayLayout)
	}
	return t, nil
}
