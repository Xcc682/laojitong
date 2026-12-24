package app

import (
	"strings"
	"time"
)

// EffectiveInterval 计算某段起止时间的“计入区间”。
// 规则（PRD F06 / DEMO-1）：起点取区间起点与计划开始较晚者；
// 终点取区间终点、计划结束、提前结束（结场）时刻中最早者。
// 返回半开区间 [start, end)。closedAt 为 nil 时忽略提前结束项。
func EffectiveInterval(start, end, planStart, planEnd time.Time, closedAt *time.Time) (time.Time, time.Time, bool) {
	s := start
	if planStart.After(s) {
		s = planStart
	}
	e := end
	if planEnd.Before(e) {
		e = planEnd
	}
	if closedAt != nil && closedAt.Before(e) {
		e = *closedAt
	}
	if !e.After(s) {
		return s, e, false
	}
	return s, e, true
}

// EffectiveMinutes 单场有效分钟：max(0, floor((终点-起点)秒差/60))，先算完整秒差再向下取整。
func EffectiveMinutes(start, end time.Time) int {
	d := end.Sub(start)
	if d <= 0 {
		return 0
	}
	return int(d / time.Minute)
}

// IntervalsOverlap 半开区间重叠判断：14:00–16:00 与 16:00–17:00 不重叠（首尾相接允许）。
func IntervalsOverlap(aStart, aEnd, bStart, bEnd time.Time) bool {
	return aStart.Before(bEnd) && bStart.Before(aEnd)
}

// ParseTimeIn 解析前端传入的时间字符串，无时区时按 loc 解释。
func ParseTimeIn(s string, loc *time.Location) (time.Time, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, false
	}
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t.In(loc), true
	}
	layouts := []string{
		"2006-01-02T15:04:05",
		"2006-01-02T15:04",
		"2006-01-02 15:04:05",
		"2006-01-02 15:04",
	}
	for _, l := range layouts {
		if t, err := time.ParseInLocation(l, s, loc); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

// FormatTime 统一输出带时区的 ISO8601（精确到秒）。
func FormatTime(t time.Time, loc *time.Location) string {
	return t.In(loc).Format(time.RFC3339)
}

// FormatTimePtr 空值输出 null。
func FormatTimePtr(t *time.Time, loc *time.Location) *string {
	if t == nil {
		return nil
	}
	s := FormatTime(*t, loc)
	return &s
}

func localDate(t time.Time, loc *time.Location) string {
	return t.In(loc).Format("2006-01-02")
}

func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

func maxTime(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}
