package app

import (
	"testing"
	"time"
)

func mustLoc(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		t.Fatalf("load Asia/Shanghai: %v", err)
	}
	return loc
}

func at(loc *time.Location, day, h, m, s int) time.Time {
	return time.Date(2026, 12, day, h, m, s, 0, loc)
}

// T12 时间裁剪：PRD F06 示例表逐条固化。
func TestEffectiveMinutesClipping(t *testing.T) {
	loc := mustLoc(t)
	planStart, planEnd := at(loc, 19, 14, 0, 0), at(loc, 19, 16, 0, 0)
	cases := []struct {
		name        string
		in, out     time.Time
		closedAt    *time.Time
		wantMinutes int
		wantOK      bool
		wantStart   time.Time
		wantEnd     time.Time
	}{
		{"13:55 入 16:04 出 → 120", at(loc, 19, 13, 55, 0), at(loc, 19, 16, 4, 0), nil, 120, true, planStart, planEnd},
		{"14:07:30 入 15:52:15 出 → 104", at(loc, 19, 14, 7, 30), at(loc, 19, 15, 52, 15), nil, 104, true, at(loc, 19, 14, 7, 30), at(loc, 19, 15, 52, 15)},
		{"15:20 提前结束，核实 15:35，14:00 入 → 最多 80", at(loc, 19, 14, 0, 0), at(loc, 19, 15, 35, 0), tp(at(loc, 19, 15, 20, 0)), 80, true, planStart, at(loc, 19, 15, 20, 0)},
		{"提前结束 15:20，15:30 出 → 80", at(loc, 19, 14, 0, 0), at(loc, 19, 15, 30, 0), tp(at(loc, 19, 15, 20, 0)), 80, true, planStart, at(loc, 19, 15, 20, 0)},
		{"迟到早退 14:30 入 15:10:59 出 → 40", at(loc, 19, 14, 30, 0), at(loc, 19, 15, 10, 59), nil, 40, true, at(loc, 19, 14, 30, 0), at(loc, 19, 15, 10, 59)},
		{"不足一分钟 → 0 分钟但区间有效", at(loc, 19, 14, 0, 0), at(loc, 19, 14, 0, 59), nil, 0, true, planStart, at(loc, 19, 14, 0, 59)},
		{"逆序区间无效", at(loc, 19, 15, 0, 0), at(loc, 19, 14, 0, 0), nil, 0, false, at(loc, 19, 15, 0, 0), at(loc, 19, 14, 0, 0)},
		{"完全在计划外（提前结束早于计划开始）无效", at(loc, 19, 13, 50, 0), at(loc, 19, 13, 55, 0), tp(at(loc, 19, 13, 55, 0)), 0, false, planStart, at(loc, 19, 13, 55, 0)},
		{"13:55 入未签退不进入计算", at(loc, 19, 13, 55, 0), at(loc, 19, 14, 0, 0), nil, 0, false, planStart, at(loc, 19, 14, 0, 0)},
	}
	for _, c := range cases {
		s, e, ok := EffectiveInterval(c.in, c.out, planStart, planEnd, c.closedAt)
		if ok != c.wantOK || !s.Equal(c.wantStart) || !e.Equal(c.wantEnd) {
			t.Errorf("%s: got (%v,%v,%v) want (%v,%v,%v)", c.name, s, e, ok, c.wantStart, c.wantEnd, c.wantOK)
		}
		if ok {
			if m := EffectiveMinutes(s, e); m != c.wantMinutes {
				t.Errorf("%s: minutes=%d want %d", c.name, m, c.wantMinutes)
			}
		}
	}
}

// T13 异常区间与重叠判定。
func TestIntervalOverlapBoundary(t *testing.T) {
	loc := mustLoc(t)
	s1, e1 := at(loc, 19, 14, 0, 0), at(loc, 19, 16, 0, 0)
	cases := []struct {
		name   string
		s2, e2 time.Time
		want   bool
	}{
		{"完全相同 → 重叠", at(loc, 19, 14, 0, 0), at(loc, 19, 16, 0, 0), true},
		{"内含 → 重叠", at(loc, 19, 14, 30, 0), at(loc, 19, 15, 30, 0), true},
		{"部分交叠 → 重叠", at(loc, 19, 15, 0, 0), at(loc, 19, 17, 0, 0), true},
		{"首尾相接 16:00 开始 → 不重叠", at(loc, 19, 16, 0, 0), at(loc, 19, 17, 0, 0), false},
		{"尾部相接 13:00–14:00 → 不重叠", at(loc, 19, 13, 0, 0), at(loc, 19, 14, 0, 0), false},
		{"完全不相交 → 不重叠", at(loc, 19, 8, 0, 0), at(loc, 19, 9, 0, 0), false},
	}
	for _, c := range cases {
		if got := IntervalsOverlap(s1, e1, c.s2, c.e2); got != c.want {
			t.Errorf("%s: got %v want %v", c.name, got, c.want)
		}
		if got := IntervalsOverlap(c.s2, c.e2, s1, e1); got != c.want {
			t.Errorf("%s(对称): got %v want %v", c.name, got, c.want)
		}
	}
}

func TestParseAndFormatTime(t *testing.T) {
	loc := mustLoc(t)
	// 带时区：换算到北京时间
	ts, ok := ParseTimeIn("2026-12-19T06:00:00Z", loc)
	if !ok || FormatTime(ts, loc) != "2026-12-19T14:00:00+08:00" {
		t.Fatalf("UTC 解析失败: %v %s", ok, FormatTime(ts, loc))
	}
	// 无时区：按北京时间解释
	for _, s := range []string{"2026-12-19T14:00", "2026-12-19T14:00:00", "2026-12-19 14:00", "2026-12-19 14:00:00", "2026-12-19T14:00:00+08:00"} {
		ts, ok := ParseTimeIn(s, loc)
		if !ok || FormatTime(ts, loc) != "2026-12-19T14:00:00+08:00" {
			t.Errorf("解析 %q 失败: ok=%v got=%s", s, ok, FormatTime(ts, loc))
		}
	}
	if _, ok := ParseTimeIn("not-a-time", loc); ok {
		t.Error("非法时间不应解析成功")
	}
	if _, ok := ParseTimeIn("", loc); ok {
		t.Error("空字符串不应解析成功")
	}
}

// termIDFor 跨 8 月边界。
func TestTermIDFor(t *testing.T) {
	loc := mustLoc(t)
	cases := []struct {
		t    time.Time
		cur  string
		prev string
	}{
		{time.Date(2026, 12, 22, 10, 0, 0, 0, loc), "2026-2027-1", "2025-2026-2"},
		{time.Date(2026, 8, 1, 10, 0, 0, 0, loc), "2026-2027-1", "2025-2026-2"},
		{time.Date(2026, 7, 31, 10, 0, 0, 0, loc), "2025-2026-2", "2025-2026-1"},
		{time.Date(2027, 2, 15, 10, 0, 0, 0, loc), "2026-2027-2", "2026-2027-1"},
	}
	for _, c := range cases {
		if got := termIDFor(c.t, loc); got != c.cur {
			t.Errorf("termIDFor(%v)=%s want %s", c.t, got, c.cur)
		}
		if got := prevTermIDFor(c.t, loc); got != c.prev {
			t.Errorf("prevTermIDFor(%v)=%s want %s", c.t, got, c.prev)
		}
	}
}

func TestCSVSafe(t *testing.T) {
	cases := map[string]string{
		"=SUM(A1:A2)": "'=SUM(A1:A2)",
		"+1+1":        "'+1+1",
		"-2":          "'-2",
		"@cmd":        "'@cmd",
		"普通活动":        "普通活动",
		"":            "",
		"A1":          "A1",
		"—":           "—",
	}
	for in, want := range cases {
		if got := csvSafe(in); got != want {
			t.Errorf("csvSafe(%q)=%q want %q", in, got, want)
		}
	}
}
