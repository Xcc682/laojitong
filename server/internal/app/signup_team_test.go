package app

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"
)

// ---- P0A 发布/报名区间/多人指派集成测试辅助 ----

type p0aWindow struct {
	SignupStart time.Time
	Deadline    time.Time
	StartAt     time.Time
	EndAt       time.Time
}

func (e *testEnv) p0aWindowOn(day, sh, sm, eh, em int) p0aWindow {
	ss := e.now().Add(-2 * time.Hour).Truncate(time.Second)
	st := e.dayAt(day, sh, sm)
	en := e.dayAt(day, eh, em)
	return p0aWindow{SignupStart: ss, Deadline: st.Add(-30 * time.Minute), StartAt: st, EndAt: en}
}

func (e *testEnv) p0aBodyWindow(title string, leaders []string, w p0aWindow) map[string]any {
	g := seedVenueGeo["A-LIVE1"]
	return map[string]any{
		"title": title, "campus": "紫霄校区", "place": "P0A 测试集合点",
		"task": "完成 P0A 测试区域清扫", "standard": "分区验收合格",
		"notes": "P0A 集成测试活动", "capacity": 10,
		"start_at": e.iso(w.StartAt), "end_at": e.iso(w.EndAt),
		"signup_start": e.iso(w.SignupStart), "deadline": e.iso(w.Deadline),
		"leader_accounts": append([]string{}, leaders...),
		"geo_lat":         g.Lat, "geo_lng": g.Lng, "geo_radius_m": g.RadiusM,
		"attendance_mode": "code", "publish": true,
	}
}

func (e *testEnv) p0aBodyOn(title string, leaders []string, day int) (map[string]any, p0aWindow) {
	w := e.p0aWindowOn(day, 10, 0, 12, 0)
	return e.p0aBodyWindow(title, leaders, w), w
}

// p0aFindActivityOpt 在 state 中按编号查找活动，不存在时返回 nil（不触发测试失败）。
func p0aFindActivityOpt(st map[string]any, id string) map[string]any {
	list, _ := st["activities"].([]any)
	for _, it := range list {
		m, _ := it.(map[string]any)
		if str(m["id"]) == id {
			return m
		}
	}
	return nil
}

// p0aFreshLogin 绕过 testEnv 的 token 缓存，模拟第二个独立会话。
func (e *testEnv) p0aFreshLogin(account string) string {
	e.t.Helper()
	r := e.req(http.MethodPost, "/sessions", "", map[string]any{"account": account, "password": "demo123"})
	if r.Status != http.StatusOK || str(r.Body["token"]) == "" {
		e.t.Fatalf("独立会话登录 %s 失败: %d %s", account, r.Status, string(r.Raw))
	}
	return str(r.Body["token"])
}

func p0aLeaders(t *testing.T, act map[string]any) []map[string]any {
	t.Helper()
	raw, ok := act["leaders"].([]any)
	if !ok {
		t.Fatalf("活动缺少 leaders 数组: %v", act)
	}
	out := make([]map[string]any, 0, len(raw))
	for _, it := range raw {
		out = append(out, it.(map[string]any))
	}
	return out
}

func p0aLeaderAccounts(t *testing.T, act map[string]any) []string {
	t.Helper()
	leaders := p0aLeaders(t, act)
	out := make([]string, 0, len(leaders))
	for _, l := range leaders {
		out = append(out, str(l["account"]))
	}
	return out
}

func p0aAssertAccounts(t *testing.T, act map[string]any, want ...string) {
	t.Helper()
	got := p0aLeaderAccounts(t, act)
	if len(got) != len(want) {
		t.Fatalf("带队名单应有 %d 人，实际 %v", len(want), got)
	}
	// leaders 按 student_id 升序输出；这里只要求集合一致，逐项核对账号与姓名存在。
	for _, acct := range want {
		found := false
		for _, x := range got {
			if x == acct {
				found = true
			}
		}
		if !found {
			t.Fatalf("带队名单缺少 %s，实际 %v", acct, got)
		}
	}
	for _, l := range p0aLeaders(t, act) {
		if str(l["id"]) == "" || str(l["name"]) == "" || str(l["account"]) == "" {
			t.Fatalf("leaders 项缺少 id/name/account: %v", l)
		}
	}
}

func p0aAssertTimes(t *testing.T, act map[string]any, w p0aWindow, loc *time.Location) {
	t.Helper()
	want := map[string]string{
		"signup_start": FormatTime(w.SignupStart, loc),
		"deadline":     FormatTime(w.Deadline, loc),
		"start_at":     FormatTime(w.StartAt, loc),
		"end_at":       FormatTime(w.EndAt, loc),
	}
	for k, v := range want {
		if str(act[k]) != v {
			t.Errorf("字段 %s 回读应为 %s，实际 %v", k, v, act[k])
		}
	}
}

func p0aActivityRow(e *testEnv, id string) map[string]any {
	return findActivity(e.t, e.state(e.login("admin")), id)
}

func p0aCount(e *testEnv, sql string, args ...any) int {
	e.t.Helper()
	var n int
	if err := e.app.DB.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		e.t.Fatalf("查询计数失败: %v\nSQL: %s", err, sql)
	}
	return n
}

func p0aDBTime(e *testEnv, id, col string) *time.Time {
	e.t.Helper()
	var t *time.Time
	if err := e.app.DB.QueryRow(context.Background(), `SELECT `+col+` FROM activities WHERE id=$1`, id).Scan(&t); err != nil {
		e.t.Fatalf("查询活动时间失败: %v", err)
	}
	return t
}

// ---- 测试 1：三条发布路径、四时间点回读、第二会话一致 ----

func TestP0APublishPathsAndReadback(t *testing.T) {
	e := newTestEnv(t)
	admin := e.login("admin")
	admin2 := e.p0aFreshLogin("admin") // 第二个独立会话

	// 路径 1：POST /activities 直接发布；重复账号去重；报名区间跨日。
	body1, w1 := e.p0aBodyOn("直接发布双带队", []string{"stu2", "s01", "stu2"}, 1)
	r1 := e.ok(http.MethodPost, "/activities", admin, body1)
	id1 := str(r1["id"])
	if str(r1["activity"].(map[string]any)["status"]) != "published" || num(r1["version"]) != 1 {
		t.Fatalf("直接发布结果异常: %v", r1)
	}
	act1 := r1["activity"].(map[string]any)
	p0aAssertTimes(t, act1, w1, e.loc)
	p0aAssertAccounts(t, act1, "s01", "stu2")
	// 第二个会话读取一致
	st2 := findActivity(t, e.state(admin2), id1)
	p0aAssertTimes(t, st2, w1, e.loc)
	p0aAssertAccounts(t, st2, "s01", "stu2")
	if num(st2["version"]) != 1 || str(st2["status"]) != "published" || st2["signup_start"] == nil {
		t.Fatalf("第二会话读取不一致: %v", st2)
	}
	// 报名开始与截止跨日，数据库保存真实时间而非截止时间
	savedStart := p0aDBTime(e, id1, "signup_start")
	if savedStart == nil || !savedStart.Equal(w1.SignupStart) || savedStart.Equal(w1.Deadline) {
		t.Fatalf("signup_start 保存错误: %v want %v", savedStart, w1.SignupStart)
	}
	// 学生端只看到 leading 布尔值，不泄露名单/坐标；未报名时 joined=false
	for _, acct := range []string{"s01", "stu2"} {
		act := findActivity(t, e.state(e.login(acct)), id1)
		if act["leading"] != true || act["joined"] != false || act["leaders"] != nil || act["leader_name"] != nil {
			t.Fatalf("%s 学生视角异常: %v", acct, act)
		}
		p0aAssertTimes(t, act, w1, e.loc)
	}
	if act := findActivity(t, e.state(e.login("s02")), id1); act["leading"] != false {
		t.Fatalf("无关学生不应获得带队权限: %v", act)
	}

	// 路径 2：新建草稿（缺任务/时间/围栏）→ 第二次 PATCH 草稿发布（未传 leader_accounts，沿用草稿名单）
	draftBody, w2 := e.p0aBodyOn("草稿PATCH发布", []string{"s01", "stu2"}, 2)
	draftBody["publish"] = false
	for _, k := range []string{"task", "standard", "notes", "geo_lat", "geo_lng", "geo_radius_m", "start_at", "end_at", "signup_start", "deadline"} {
		delete(draftBody, k)
	}
	dr := e.ok(http.MethodPost, "/activities", admin, draftBody)
	id2, v2 := str(dr["id"]), num(dr["version"])
	d2 := findActivity(t, e.state(admin2), id2)
	if str(d2["status"]) != "draft" || d2["start_at"] != nil || d2["signup_start"] != nil || d2["deadline"] != nil || d2["end_at"] != nil {
		t.Fatalf("草稿不应带时间: %v", d2)
	}
	p0aAssertAccounts(t, d2, "s01", "stu2")
	if p0aFindActivityOpt(e.state(e.login("s02")), id2) != nil {
		t.Fatal("学生端不应看到草稿")
	}
	pub2 := e.p0aBodyWindow("草稿PATCH发布最终", nil, w2)
	delete(pub2, "leader_accounts") // 不重传名单，按草稿最终名单发布
	pub2["publish"] = true
	pub2["version"] = v2
	pr := e.ok(http.MethodPatch, "/activities/"+id2, admin, pub2)
	if num(pr["version"]) != v2+1 || str(pr["activity"].(map[string]any)["status"]) != "published" {
		t.Fatalf("草稿 PATCH 发布失败: %v", pr)
	}
	act2 := findActivity(t, e.state(admin2), id2)
	p0aAssertTimes(t, act2, w2, e.loc)
	p0aAssertAccounts(t, act2, "s01", "stu2")

	// 路径 3：新建完整草稿 → POST /activities/:id/actions publish
	draft3, w3 := e.p0aBodyOn("草稿ACTION发布", []string{"stu2", "s01"}, 3)
	draft3["publish"] = false
	dr3 := e.ok(http.MethodPost, "/activities", admin, draft3)
	id3, v3 := str(dr3["id"]), num(dr3["version"])
	if str(dr3["activity"].(map[string]any)["status"]) != "draft" {
		t.Fatalf("草稿状态不正确: %v", dr3)
	}
	ar := e.ok(http.MethodPost, "/activities/"+id3+"/actions", admin, map[string]any{"action": "publish", "version": v3})
	if str(ar["status"]) != "published" || num(ar["version"]) != v3+1 {
		t.Fatalf("actions publish 失败: %v", ar)
	}
	act3 := findActivity(t, e.state(admin2), id3)
	p0aAssertTimes(t, act3, w3, e.loc)
	p0aAssertAccounts(t, act3, "s01", "stu2")
	if num(act3["version"]) != v3+1 || act3["signup_start"] == nil {
		t.Fatalf("第三路径发布回读异常: %v", act3)
	}
	// 三条路径都写审计
	if n := p0aCount(e, `SELECT count(*) FROM audit_logs WHERE action='activity_publish' AND object_id=$1`, id3); n != 1 {
		t.Fatalf("actions publish 应写 activity_publish 审计，实际 %d", n)
	}
	if n := p0aCount(e, `SELECT count(*) FROM audit_logs WHERE action='activity_leader' AND object_id=$1`, id1); n < 1 {
		t.Fatalf("多人指派应写 activity_leader 审计，实际 %d", n)
	}
}

// ---- 测试 2：发布/草稿时间校验、字段定位、显式 null 与未传 ----

func TestP0ATimeValidationAndDraftRules(t *testing.T) {
	e := newTestEnv(t)
	host := e.login("host")
	base, w := e.p0aBodyOn("校验活动", []string{"stu2"}, 1)
	base["publish"] = true

	// 逐项非法发布：字段名准确，直接请求不放行。
	bad := []struct {
		name   string
		mutate func(map[string]any)
		field  string
	}{
		{"缺报名开始", func(b map[string]any) { delete(b, "signup_start") }, "signup_start"},
		{"报名开始空串", func(b map[string]any) { b["signup_start"] = "" }, "signup_start"},
		{"报名开始null", func(b map[string]any) { b["signup_start"] = nil }, "signup_start"},
		{"开始等于截止", func(b map[string]any) { b["signup_start"] = b["deadline"] }, "signup_start"},
		{"开始晚于截止", func(b map[string]any) { b["signup_start"] = e.iso(e.dayAt(1, 10, 0)) }, "signup_start"},
		{"截止晚于开始", func(b map[string]any) { b["deadline"] = e.iso(w.StartAt.Add(time.Minute)) }, "deadline"},
		{"开始等于结束", func(b map[string]any) { b["start_at"] = b["end_at"] }, "end_at"},
		{"结束早于开始", func(b map[string]any) { b["end_at"] = e.iso(w.StartAt.Add(-time.Minute)) }, "end_at"},
		{"活动跨日", func(b map[string]any) { b["end_at"] = e.iso(e.dayAt(2, 12, 0)) }, "end_at"},
		{"结束跨日且更早", func(b map[string]any) { b["end_at"] = e.iso(e.dayAt(0, 12, 0)) }, "end_at"},
		{"活动日期超学期", func(b map[string]any) {
			b["signup_start"] = e.iso(e.dayAt(-41, 8, 0))
			b["deadline"] = e.iso(e.dayAt(-40, 9, 0))
			b["start_at"] = e.iso(e.dayAt(-40, 10, 0))
			b["end_at"] = e.iso(e.dayAt(-40, 12, 0))
		}, "start_at"},
		{"截止早于当前", func(b map[string]any) {
			b["signup_start"] = e.iso(e.dayAt(-2, 8, 0))
			b["deadline"] = e.iso(e.dayAt(-1, 9, 0))
			b["start_at"] = e.iso(e.dayAt(-1, 10, 0))
			b["end_at"] = e.iso(e.dayAt(-1, 12, 0))
		}, "deadline"},
		{"开始只填时分", func(b map[string]any) { b["start_at"] = "T14:00" }, "start_at"},
		{"报名开始只填时分", func(b map[string]any) { b["signup_start"] = "14:00" }, "signup_start"},
		{"截止日期缺时分", func(b map[string]any) { b["deadline"] = "2026-12-26" }, "deadline"},
		{"结束为空串", func(b map[string]any) { b["end_at"] = "" }, "end_at"},
		{"缺带队人", func(b map[string]any) { delete(b, "leader_accounts") }, "leader_accounts"},
		{"空带队人数组", func(b map[string]any) { b["leader_accounts"] = []string{} }, "leader_accounts"},
		{"带队人含外院", func(b map[string]any) { b["leader_accounts"] = []string{"stu2", "d01"} }, "leader_accounts"},
		{"带队人含管理员", func(b map[string]any) { b["leader_accounts"] = []string{"stu2", "admin"} }, "leader_accounts"},
		{"带队人不存在", func(b map[string]any) { b["leader_accounts"] = []string{"stu2", "ghost"} }, "leader_accounts"},
		{"名额为0", func(b map[string]any) { b["capacity"] = 0 }, "capacity"},
		{"名额超限", func(b map[string]any) { b["capacity"] = 501 }, "capacity"},
		{"标题过短", func(b map[string]any) { b["title"] = "短" }, "title"},
		{"校区为空", func(b map[string]any) { b["campus"] = "" }, "campus"},
		{"集合点为空", func(b map[string]any) { b["place"] = "" }, "place"},
		{"任务为空", func(b map[string]any) { b["task"] = "" }, "task"},
		{"完成标准超长", func(b map[string]any) { b["standard"] = strings.Repeat("标", 501) }, "standard"},
		{"坐标零点", func(b map[string]any) { b["geo_lat"], b["geo_lng"] = 0, 0 }, "geo_lat"},
	}
	for _, tc := range bad {
		body := cloneMap(base)
		tc.mutate(body)
		r := e.req(http.MethodPost, "/activities", host, body)
		if r.Status != 422 || str(r.Body["code"]) != "VALIDATION_ERROR" || str(r.Body["field"]) != tc.field {
			t.Errorf("%s: 期望 422 field=%s，实际 %d field=%v msg=%v body=%s", tc.name, tc.field, r.Status, r.Body["field"], r.Body["message"], string(r.Raw))
			continue
		}
		if str(r.Body["message"]) == "" {
			t.Errorf("%s: 缺少中文错误提示", tc.name)
		}
		if tc.field == "leader_accounts" && tc.name == "带队人含外院" {
			msg := str(r.Body["message"])
			if !strings.Contains(msg, "d01") || !strings.Contains(msg, "不在管理范围内") {
				t.Errorf("外院冲突提示应指明账号与原因，实际: %s", msg)
			}
		}
	}
	// 所有非法直接发布都不应留下半成品活动
	if n := p0aCount(e, `SELECT count(*) FROM activities WHERE title=$1`, "校验活动"); n != 0 {
		t.Fatalf("非法发布产生了 %d 个半成品活动", n)
	}

	// 截止时间等于开始时间允许（deadline <= start_at）；报名区间跨日。
	okBody := cloneMap(base)
	okBody["deadline"] = okBody["start_at"]
	wOk := w
	wOk.Deadline = w.StartAt
	r := e.ok(http.MethodPost, "/activities", host, okBody)
	id := str(r["id"])
	p0aAssertTimes(t, findActivity(t, e.state(host), id), wOk, e.loc)

	// 草稿已填字段同样校验（缺项允许，非法已填值拒绝且不落库）。
	draftBad := []struct {
		name   string
		mutate func(map[string]any)
		field  string
	}{
		{"草稿报名开始等于截止", func(b map[string]any) { b["signup_start"] = b["deadline"] }, "signup_start"},
		{"草稿开始等于结束", func(b map[string]any) { b["start_at"] = b["end_at"] }, "end_at"},
		{"草稿活动跨日", func(b map[string]any) { b["end_at"] = e.iso(e.dayAt(2, 12, 0)) }, "end_at"},
		{"草稿截止晚于开始", func(b map[string]any) { b["deadline"] = e.iso(w.StartAt.Add(time.Minute)) }, "deadline"},
		{"草稿外院带队人", func(b map[string]any) { b["leader_accounts"] = []string{"d01"} }, "leader_accounts"},
		{"草稿时间格式错", func(b map[string]any) { b["signup_start"] = "bad" }, "signup_start"},
		{"草稿活动日期超学期", func(b map[string]any) {
			b["signup_start"] = e.iso(e.dayAt(-41, 8, 0))
			b["deadline"] = e.iso(e.dayAt(-40, 9, 0))
			b["start_at"] = e.iso(e.dayAt(-40, 10, 0))
			b["end_at"] = e.iso(e.dayAt(-40, 12, 0))
		}, "start_at"},
	}
	for _, tc := range draftBad {
		body, _ := e.p0aBodyOn("草稿校验失败", []string{"stu2"}, 1)
		body["publish"] = false
		tc.mutate(body)
		rr := e.req(http.MethodPost, "/activities", host, body)
		if rr.Status != 422 || str(rr.Body["code"]) != "VALIDATION_ERROR" || str(rr.Body["field"]) != tc.field {
			t.Errorf("%s: 期望 422 field=%s，实际 %d field=%v msg=%v", tc.name, tc.field, rr.Status, rr.Body["field"], rr.Body["message"])
		}
	}
	if n := p0aCount(e, `SELECT count(*) FROM activities WHERE title=$1`, "草稿校验失败"); n != 0 {
		t.Fatalf("非法草稿保存产生了 %d 个半成品活动", n)
	}

	// 草稿允许缺项；未传字段保持原值，显式 null/空数组清空。
	bodyD, wd := e.p0aBodyOn("草稿保留与清空", []string{"stu2", "s01"}, 2)
	bodyD["publish"] = false
	dr := e.ok(http.MethodPost, "/activities", host, bodyD)
	did, dv := str(dr["id"]), num(dr["version"])
	if str(findActivity(t, e.state(host), did)["status"]) != "draft" {
		t.Fatal("应创建草稿")
	}
	// 非法修改整批回滚，原值保留
	badUp := cloneMap(bodyD)
	badUp["title"] = "不应写入"
	badUp["signup_start"] = badUp["deadline"]
	badUp["version"] = dv
	e.fail(http.MethodPatch, "/activities/"+did, host, badUp, 422, "VALIDATION_ERROR")
	cur := findActivity(t, e.state(host), did)
	p0aAssertTimes(t, cur, wd, e.loc)
	if str(cur["title"]) != "草稿保留与清空" || num(cur["version"]) != dv {
		t.Fatalf("失败的草稿修改不应改变原值: %v", cur)
	}
	// 只改备注，未传时间/名单：保持原值
	up := e.ok(http.MethodPatch, "/activities/"+did, host, map[string]any{"notes": "只改备注", "version": dv})
	dv = num(up["version"])
	cur = findActivity(t, e.state(host), did)
	p0aAssertTimes(t, cur, wd, e.loc)
	p0aAssertAccounts(t, cur, "stu2", "s01")
	// 显式 null 清空报名开始；未传 deadline/leader_accounts 不变
	up = e.ok(http.MethodPatch, "/activities/"+did, host, map[string]any{"signup_start": nil, "version": dv})
	dv = num(up["version"])
	cur = findActivity(t, e.state(host), did)
	if cur["signup_start"] != nil || str(cur["deadline"]) != e.iso(wd.Deadline) {
		t.Fatalf("显式 null 清空报名开始失败或误清截止: %v", cur)
	}
	p0aAssertAccounts(t, cur, "stu2", "s01")
	// 显式 null 清空带队名单
	up = e.ok(http.MethodPatch, "/activities/"+did, host, map[string]any{"leader_accounts": nil, "version": dv})
	dv = num(up["version"])
	cur = findActivity(t, e.state(host), did)
	if len(p0aLeaders(t, cur)) != 0 || str(cur["deadline"]) != e.iso(wd.Deadline) {
		t.Fatalf("显式 null 清空名单失败: %v", cur)
	}
	// 缺报名开始与带队人同时存在时，发布校验按表单顺序先报带队人
	e.fail(http.MethodPatch, "/activities/"+did, host, map[string]any{"publish": true, "version": dv}, 422, "VALIDATION_ERROR")
	// 补回名单与报名开始后草稿保存成功
	up = e.ok(http.MethodPatch, "/activities/"+did, host, map[string]any{"leader_accounts": []string{"stu2"}, "signup_start": e.iso(wd.SignupStart), "version": dv})
	dv = num(up["version"])
	cur = findActivity(t, e.state(host), did)
	p0aAssertTimes(t, cur, wd, e.loc)
	p0aAssertAccounts(t, cur, "stu2")
	// 再发布成功
	pr := e.ok(http.MethodPatch, "/activities/"+did, host, map[string]any{"publish": true, "version": dv})
	if str(pr["activity"].(map[string]any)["status"]) != "published" {
		t.Fatalf("补全后发布失败: %v", pr)
	}
	// 发布后改 signup_start → 409 FIELD_LOCKED；显式 null 同样锁定
	afterV := num(pr["version"])
	er := e.fail(http.MethodPatch, "/activities/"+did, host, map[string]any{"signup_start": e.iso(wd.SignupStart.Add(time.Hour)), "version": afterV}, 409, "FIELD_LOCKED")
	if str(er["field"]) != "signup_start" {
		t.Errorf("已发布改 signup_start 应返回 field=signup_start，实际 %v", er["field"])
	}
	er = e.fail(http.MethodPatch, "/activities/"+did, host, map[string]any{"signup_start": nil, "version": afterV}, 409, "FIELD_LOCKED")
	if str(er["field"]) != "signup_start" {
		t.Errorf("已发布清空 signup_start 应返回 field=signup_start，实际 %v", er["field"])
	}
	// 未改变时间时允许修改备注
	e.ok(http.MethodPatch, "/activities/"+did, host, map[string]any{"notes": "发布后备注", "start_at": e.iso(wd.StartAt), "signup_start": e.iso(wd.SignupStart), "version": afterV})
}

func cloneMap(in map[string]any) map[string]any {
	out := make(map[string]any, len(in))
	for k, v := range in {
		if arr, ok := v.([]string); ok {
			out[k] = append([]string{}, arr...)
			continue
		}
		out[k] = v
	}
	return out
}

// ---- 测试 3：旧活动无 signup_start 兼容、开放前拒绝与开始/结束边界 ----

func TestP0ALegacySignupAndBoundary(t *testing.T) {
	e := newTestEnv(t)
	admin, s02 := e.login("admin"), e.login("s02")

	// 旧已发布活动 A-101 无 signup_start：按“发布即开放”兼容读取，绝不回填虚假历史时间或把 deadline 当开始。
	legacy := findActivity(t, e.state(admin), "A-101")
	if legacy["signup_start"] != nil {
		t.Fatalf("旧活动无 signup_start 时应回显 null: %v", legacy["signup_start"])
	}
	if saved := p0aDBTime(e, "A-101", "signup_start"); saved != nil {
		t.Fatalf("不得回填历史报名开始时间: %v", saved)
	}
	stuLegacy := findActivity(t, e.state(s02), "A-101")
	if stuLegacy["signup_start"] != nil {
		t.Fatalf("学生端旧活动 signup_start 应为 null，而非 deadline: %v", stuLegacy["signup_start"])
	}
	if want := e.iso(*p0aDBTime(e, "A-101", "created_at")); stuLegacy["signup_open_at"] != want {
		t.Fatalf("直接生成的演示活动应展示开放时间 %s，实际 %v", want, stuLegacy["signup_open_at"])
	}
	// 先存草稿再发布的旧活动：不得把草稿创建时间当成开放时间。
	published := e.now().Add(-time.Hour).Truncate(time.Second)
	e.exec(`INSERT INTO audit_logs(at,actor_id,actor_name,action,object_type,object_id,detail)
		VALUES ($1,'U-ADMIN','admin','activity_create','activity','A-103','{"status":"draft"}'),
		       ($2,'U-HOST','陈老师','activity_publish','activity','A-103','{}')`, published.Add(-time.Hour), published)
	snapshot := e.state(s02)
	if got := findActivity(t, snapshot, "A-103")["publisher_name"]; got != "陈老师" {
		t.Fatalf("应显示首次发布人而非创建者，实际 %v", got)
	}
	if stuLegacy["publisher_name"] != stuLegacy["owner_name"] {
		t.Fatal("无发布日志时应使用活动所属账号")
	}
	if got := findActivity(t, snapshot, "A-103")["signup_open_at"]; got != e.iso(published) {
		t.Fatalf("旧活动应显示首次发布时间，实际 %v", got)
	}
	if got := findActivity(t, snapshot, "A-H04")["signup_open_at"]; got != nil {
		t.Fatalf("不得展示晚于截止时间的创建时间: %v", got)
	}
	enr := e.ok(http.MethodPut, "/activities/A-101/enrollment", s02, map[string]any{"active": true})
	if str(enr["enrollment_state"]) != "pending" || enr["joined"] != false || num(enr["count"]) != 0 {
		t.Fatalf("旧活动按发布即开放应允许提交申请: %v", enr)
	}
	if len(recordsOf(e.state(s02), "A-101")) != 0 {
		t.Fatal("待审申请不应生成劳动记录")
	}
	st := findActivity(t, e.state(s02), "A-101")
	if st["joined"] != false || str(st["enrollment_state"]) != "pending" || num(st["count"]) != 0 {
		t.Fatalf("待审状态展示异常: %v", st)
	}
	if saved := p0aDBTime(e, "A-101", "signup_start"); saved != nil {
		t.Fatalf("报名后仍不得回填 signup_start: %v", saved)
	}

	// 未来开放场次：开放前直接调用报名接口必须被拒，不产生申请。
	wf := e.p0aWindowOn(2, 10, 0, 12, 0)
	wf.SignupStart = e.now().Add(time.Hour).Truncate(time.Second)
	body := e.p0aBodyWindow("未来开放场次", []string{"stu2"}, wf)
	body["publish"] = true
	cr := e.ok(http.MethodPost, "/activities", admin, body)
	id := str(cr["id"])
	er := e.fail(http.MethodPut, "/activities/"+id+"/enrollment", s02, map[string]any{"active": true}, 409, "SIGNUP_NOT_OPEN")
	if !strings.Contains(str(er["message"]), "报名") {
		t.Errorf("未开放提示应包含“报名”: %v", er["message"])
	}
	if n := p0aCount(e, `SELECT count(*) FROM enrollments WHERE activity_id=$1 AND student_id=$2`, id, "U-S02"); n != 0 {
		t.Fatalf("开放前被拒后不应留下申请记录，实际 %d", n)
	}
	stBefore := findActivity(t, e.state(s02), id)
	if stBefore["joined"] != false || num(stBefore["count"]) != 0 || str(stBefore["signup_start"]) != e.iso(wf.SignupStart) || stBefore["signup_open_at"] != nil {
		t.Fatalf("开放前学生查看活动与开放时间异常: %v", stBefore)
	}

	// 开始边界：把报名开始设为当前时刻；请求到达时 now >= signup_start，应允许提交。
	e.exec(`UPDATE activities SET signup_start=$2 WHERE id=$1`, id, time.Now())
	enr2 := e.ok(http.MethodPut, "/activities/"+id+"/enrollment", s02, map[string]any{"active": true})
	if str(enr2["enrollment_state"]) != "pending" || enr2["joined"] != false {
		t.Fatalf("到达开放时刻应允许提交待审申请: %v", enr2)
	}
	stOpen := findActivity(t, e.state(s02), id)
	if stOpen["joined"] != false || str(stOpen["enrollment_state"]) != "pending" || num(stOpen["count"]) != 0 {
		t.Fatalf("待审不占名额且 joined=false: %v", stOpen)
	}

	// 结束前允许：另一名学生在截止前可正常提交。
	enr3 := e.ok(http.MethodPut, "/activities/"+id+"/enrollment", e.login("s04"), map[string]any{"active": true})
	if str(enr3["enrollment_state"]) != "pending" || enr3["joined"] != false {
		t.Fatalf("截止前应允许提交: %v", enr3)
	}

	// 结束边界：把截止设为当前时刻；请求到达时 now >= deadline，应拒绝新申请。
	e.exec(`UPDATE activities SET deadline=$2 WHERE id=$1`, id, time.Now())
	e.fail(http.MethodPut, "/activities/"+id+"/enrollment", e.login("s05"), map[string]any{"active": true}, 409, "DEADLINE_PASSED")
	if n := p0aCount(e, `SELECT count(*) FROM enrollments WHERE activity_id=$1 AND student_id=$2`, id, "U-S05"); n != 0 {
		t.Fatalf("截止后拒绝不应留下申请记录，实际 %d", n)
	}
	// 已在截止前提交的待审申请不受影响
	if n := p0aCount(e, `SELECT count(*) FROM enrollments WHERE activity_id=$1 AND state='pending'`, id); n != 2 {
		t.Fatalf("截止后原有待审申请应保留 2 条，实际 %d", n)
	}
}

// ---- 测试 4：多人指派/改派/移除、冲突、待审保护与撤权停码 ----

func TestP0ATeamAssignmentRules(t *testing.T) {
	e := newTestEnv(t)
	admin, s01, s05, stu2 := e.collegeAdmin(), e.login("s01"), e.login("s05"), e.login("stu2")

	bodyA, _ := e.p0aBodyOn("多人指派主活动", []string{"stu2"}, 1)
	r := e.ok(http.MethodPost, "/activities", admin, bodyA)
	aID, v := str(r["id"]), num(r["version"])
	if v != 1 {
		t.Fatalf("活动初始版本应为 1，实际 %d", v)
	}
	p0aAssertAccounts(t, findActivity(t, e.state(admin), aID), "stu2")

	// 1) accounts 完整集合：去重、改派为两人，版本递增；学生端 leading 同步。
	r = e.ok(http.MethodPut, "/activities/"+aID+"/leader", admin, map[string]any{"accounts": []string{"stu2", "s01", "s01"}, "version": v})
	v = num(r["version"])
	if v != 2 || num(r["version"]) != 2 {
		t.Fatalf("去重改派后版本应为 2，实际 %v", r)
	}
	act := findActivity(t, e.state(admin), aID)
	p0aAssertAccounts(t, act, "stu2", "s01")
	if got := p0aLeaderAccounts(t, act); len(got) != 2 || got[0] != "s01" || got[1] != "stu2" {
		t.Fatalf("leaders 应按 student_id 升序返回，实际 %v", got)
	}
	for _, acct := range []string{"s01", "stu2"} {
		st := findActivity(t, e.state(e.login(acct)), aID)
		if st["leading"] != true || st["joined"] != false || st["leaders"] != nil || st["leader_name"] != nil {
			t.Fatalf("%s 学生视角异常: %v", acct, st)
		}
	}
	if n := p0aCount(e, `SELECT count(*) FROM audit_logs WHERE action='activity_leader' AND object_id=$1`, aID); n < 2 {
		t.Fatalf("创建与改派应写 activity_leader 审计，实际 %d", n)
	}

	// 2) 旧单 account 请求不能覆盖或清空多人名单。
	e.fail(http.MethodPut, "/activities/"+aID+"/leader", admin, map[string]any{"account": "stu2", "version": v}, 409, "MULTIPLE_LEADERS")
	if cur := findActivity(t, e.state(admin), aID); len(p0aLeaders(t, cur)) != 2 || num(cur["version"]) != v {
		t.Fatalf("旧单账号请求不应改动多人名单: %v", cur)
	}

	// 3) 过期版本、外院/管理员/不存在/空账号整批失败；不部分覆盖。
	e.fail(http.MethodPut, "/activities/"+aID+"/leader", admin, map[string]any{"accounts": []string{"s01"}, "version": v - 1}, 409, "STALE_VERSION")
	for _, accs := range [][]string{{"s01", "d01"}, {"s01", "admin"}, {"s01", "ghost"}, {"s01", ""}} {
		er := e.fail(http.MethodPut, "/activities/"+aID+"/leader", admin, map[string]any{"accounts": accs, "version": v}, 422, "VALIDATION_ERROR")
		if str(er["field"]) != "accounts" {
			t.Errorf("无效名单应报 field=accounts，实际 %v", er["field"])
		}
		if len(accs) == 2 && accs[1] == "d01" {
			if msg := str(er["message"]); !strings.Contains(msg, "d01") || !strings.Contains(msg, "不在管理范围内") {
				t.Errorf("外院账号提示不明确: %s", msg)
			}
		}
	}
	if cur := findActivity(t, e.state(admin), aID); len(p0aLeaders(t, cur)) != 2 || num(cur["version"]) != v {
		t.Fatalf("无效名单不应改动现有名单或版本: %v", cur)
	}

	// 4) 参与者与待审申请：s04 通过后成为 active；stu1 保持 pending（不占名额、joined=false）。
	s04Enr := e.ok(http.MethodPut, "/activities/"+aID+"/enrollment", e.login("s04"), map[string]any{"active": true})
	if str(s04Enr["enrollment_state"]) != "pending" || s04Enr["joined"] != false {
		t.Fatalf("提交申请应为待审: %v", s04Enr)
	}
	e.ok(http.MethodPost, "/activities/"+aID+"/applications/"+str(s04Enr["id"]), s01, map[string]any{"approve": true, "version": num(s04Enr["version"])})
	st4 := findActivity(t, e.state(e.login("s04")), aID)
	if st4["joined"] != true || num(st4["count"]) != 1 || str(st4["enrollment_state"]) != "active" {
		t.Fatalf("通过后应 joined=true 且占 1 个名额: %v", st4)
	}
	pendingEnr := e.ok(http.MethodPut, "/activities/"+aID+"/enrollment", e.login("stu1"), map[string]any{"active": true})
	eid1, vp1 := str(pendingEnr["id"]), num(pendingEnr["version"])
	if str(pendingEnr["enrollment_state"]) != "pending" || pendingEnr["joined"] != false {
		t.Fatalf("stu1 申请应为待审: %v", pendingEnr)
	}
	stP := findActivity(t, e.state(e.login("stu1")), aID)
	if stP["joined"] != false || str(stP["enrollment_state"]) != "pending" || num(stP["count"]) != 1 {
		t.Fatalf("待审学生应 joined=false 且不占名额: %v", stP)
	}

	// 5) 本人本场待审/已通过不能当带队人；名单中夹杂一项冲突即整批失败。
	er := e.fail(http.MethodPut, "/activities/"+aID+"/leader", admin, map[string]any{"accounts": []string{"stu1"}, "version": v}, 409, "TIME_CONFLICT")
	if msg := str(er["message"]); !strings.Contains(msg, "stu1") || !strings.Contains(msg, "待") {
		t.Errorf("本场待审冲突提示应指明学生与原因: %s", msg)
	}
	if cf, _ := er["conflict"].(map[string]any); cf == nil || str(cf["account"]) != "stu1" || str(cf["type"]) != "enrollment_pending" ||
		str(cf["activity_id"]) != aID || str(cf["activity_title"]) != "多人指派主活动" || str(cf["student_id"]) == "" {
		t.Errorf("本场待审冲突 conflict 对象应含学生、本场活动 id/名称与类型: %v", er["conflict"])
	}
	er = e.fail(http.MethodPut, "/activities/"+aID+"/leader", admin, map[string]any{"accounts": []string{"s04"}, "version": v}, 409, "TIME_CONFLICT")
	if msg := str(er["message"]); !strings.Contains(msg, "s04") || !strings.Contains(msg, "已通过") {
		t.Errorf("本场已通过冲突提示应指明学生与原因: %s", msg)
	}
	if cf, _ := er["conflict"].(map[string]any); cf == nil || str(cf["account"]) != "s04" || str(cf["type"]) != "enrollment_active" ||
		str(cf["activity_id"]) != aID || str(cf["activity_title"]) != "多人指派主活动" {
		t.Errorf("本场已通过冲突 conflict 对象应含学生、本场活动 id/名称与类型: %v", er["conflict"])
	}
	e.fail(http.MethodPut, "/activities/"+aID+"/leader", admin, map[string]any{"accounts": []string{"s01", "stu1"}, "version": v}, 409, "TIME_CONFLICT")
	if cur := findActivity(t, e.state(admin), aID); len(p0aLeaders(t, cur)) != 2 || num(cur["version"]) != v {
		t.Fatalf("冲突名单不应部分覆盖现有名单: %v", cur)
	}

	// 6) 同期带队冲突。
	bodyB, _ := e.p0aBodyOn("同期带队活动", []string{"s02"}, 1)
	e.ok(http.MethodPost, "/activities", admin, bodyB)
	er = e.fail(http.MethodPut, "/activities/"+aID+"/leader", admin, map[string]any{"accounts": []string{"s02"}, "version": v}, 409, "TIME_CONFLICT")
	if msg := str(er["message"]); !strings.Contains(msg, "已带队") || !strings.Contains(msg, "同期带队活动") {
		t.Errorf("同期带队冲突提示不完整: %s", msg)
	}

	// 7) 同期已通过报名冲突（含相邻允许由原规则覆盖；此处重叠应拒绝）。
	wC := e.p0aWindowOn(1, 11, 0, 13, 0)
	rc := e.ok(http.MethodPost, "/activities", admin, e.p0aBodyWindow("同期已报名活动", []string{"c01"}, wC))
	cID := str(rc["id"])
	s03Enr := e.ok(http.MethodPut, "/activities/"+cID+"/enrollment", e.login("s03"), map[string]any{"active": true})
	e.ok(http.MethodPost, "/activities/"+cID+"/applications/"+str(s03Enr["id"]), e.login("c01"), map[string]any{"approve": true, "version": num(s03Enr["version"])})
	er = e.fail(http.MethodPut, "/activities/"+aID+"/leader", admin, map[string]any{"accounts": []string{"s03"}, "version": v}, 409, "TIME_CONFLICT")
	if msg := str(er["message"]); !strings.Contains(msg, "同期已报名") || !strings.Contains(msg, "同期已报名活动") {
		t.Errorf("同期已报名冲突提示不完整: %s", msg)
	}

	// 8) 移除其中一人：保留 s01，版本递增；stu2 权限立即消失；待审仍在。
	r = e.ok(http.MethodPut, "/activities/"+aID+"/leader", admin, map[string]any{"accounts": []string{"s01"}, "version": v})
	v = num(r["version"])
	if v != 3 {
		t.Fatalf("移除一人后版本应为 3，实际 %d", v)
	}
	act = findActivity(t, e.state(admin), aID)
	p0aAssertAccounts(t, act, "s01")
	if findActivity(t, e.state(stu2), aID)["leading"] != false || findActivity(t, e.state(s01), aID)["leading"] != true {
		t.Fatal("移除 stu2 后权限变化不正确")
	}
	if n := p0aCount(e, `SELECT count(*) FROM enrollments WHERE activity_id=$1 AND state='pending'`, aID); n != 1 {
		t.Fatalf("改派后原待审申请应保留，实际 %d", n)
	}

	// 9) 待审存在时不允许移除到 0：accounts 空数组与旧 account 空串均被拒。
	er = e.fail(http.MethodPut, "/activities/"+aID+"/leader", admin, map[string]any{"accounts": []string{}, "version": v}, 409, "LEADER_REQUIRED")
	if msg := str(er["message"]); !strings.Contains(msg, "待审") || num(er["pending_count"]) != 1 {
		t.Errorf("最后带队人保护提示异常: %v", er)
	}
	e.fail(http.MethodPut, "/activities/"+aID+"/leader", admin, map[string]any{"account": "", "version": v}, 409, "LEADER_REQUIRED")
	cur := findActivity(t, e.state(admin), aID)
	p0aAssertAccounts(t, cur, "s01")
	if num(cur["version"]) != v {
		t.Fatalf("被拒的清空不应改变版本: %v", cur)
	}

	// 10) 替换最后一名为其他带队人：原子生效；旧带队人旧权限立即失效，新带队人可审批。
	r = e.ok(http.MethodPut, "/activities/"+aID+"/leader", admin, map[string]any{"accounts": []string{"s05"}, "version": v})
	v = num(r["version"])
	if v != 4 {
		t.Fatalf("替换最后一名后版本应为 4，实际 %d", v)
	}
	if findActivity(t, e.state(s01), aID)["leading"] != false || findActivity(t, e.state(s05), aID)["leading"] != true {
		t.Fatal("替换最后一名后权限变化不正确")
	}
	e.fail(http.MethodGet, "/activities/"+aID+"/applications", s01, nil, 403, "FORBIDDEN")
	q := e.ok(http.MethodGet, "/activities/"+aID+"/applications", s05, nil)
	items, _ := q["items"].([]any)
	if len(items) != 1 || str(items[0].(map[string]any)["id"]) != eid1 {
		t.Fatalf("新带队人应看到原待审队列: %v", q)
	}
	e.ok(http.MethodPost, "/activities/"+aID+"/applications/"+eid1, s05, map[string]any{"approve": true, "version": vp1})
	if n := p0aCount(e, `SELECT count(*) FROM enrollments WHERE activity_id=$1 AND state='pending'`, aID); n != 0 {
		t.Fatalf("新带队人通过后待审应清零，实际 %d", n)
	}
	if st := findActivity(t, e.state(e.login("stu1")), aID); st["joined"] != true || num(st["count"]) != 2 {
		t.Fatalf("原待审学生通过后应 joined=true 且正式人数为 2: %v", st)
	}

	// 11) 待审清空后允许撤回全部；撤权后旧带队人不能再取队列。
	r = e.ok(http.MethodPut, "/activities/"+aID+"/leader", admin, map[string]any{"accounts": []string{}, "version": v})
	v = num(r["version"])
	if v != 5 {
		t.Fatalf("清空后版本应为 5，实际 %d", v)
	}
	act = findActivity(t, e.state(admin), aID)
	if len(p0aLeaders(t, act)) != 0 || findActivity(t, e.state(s05), aID)["leading"] != false {
		t.Fatalf("清空后仍有带队人或权限残留: %v", act)
	}
	e.fail(http.MethodGet, "/activities/"+aID+"/applications", s05, nil, 403, "FORBIDDEN")

	// 12) 跨院活动不可指派（隐藏为 404）；学生不可指派（403）。
	bodyOther, _ := e.p0aBodyOn("外院活动", []string{"d01"}, 1)
	ro := e.ok(http.MethodPost, "/activities", e.login("host2"), bodyOther)
	e.fail(http.MethodPut, "/activities/"+str(ro["id"])+"/leader", admin, map[string]any{"accounts": []string{"s01"}, "version": num(ro["version"])}, 404, "NOT_FOUND")
	e.fail(http.MethodPut, "/activities/"+aID+"/leader", s01, map[string]any{"accounts": []string{"s01"}, "version": v}, 403, "FORBIDDEN")

	// 13) 撤权立即停旧码（stopCodes）：开场生成现场码 → 撤回带队人 → 旧轮次失效且旧带队人不能再发码。
	bodyD, _ := e.p0aBodyOn("停码验证活动", []string{"stu2"}, 3)
	rd := e.ok(http.MethodPost, "/activities", admin, bodyD)
	dID, dv := str(rd["id"]), num(rd["version"])
	now := e.now()
	e.exec(`UPDATE activities SET start_at=$2,end_at=$3 WHERE id=$1`, dID, now.Add(-time.Minute), now.Add(time.Hour))
	op := e.ok(http.MethodPost, "/activities/"+dID+"/actions", admin, map[string]any{"action": "open", "version": dv})
	dv = num(op["version"])
	rndOld := e.ok(http.MethodPost, "/activities/"+dID+"/rounds", stu2, map[string]any{})
	oldRID := str(rndOld["round_id"])
	if oldRID == "" || str(rndOld["kind"]) != "in" {
		t.Fatalf("开场后带队人应可生成现场码: %v", rndOld)
	}
	rm := e.ok(http.MethodPut, "/activities/"+dID+"/leader", admin, map[string]any{"accounts": []string{}, "version": dv})
	dv = num(rm["version"])
	if n := p0aCount(e, `SELECT count(*) FROM code_rounds WHERE id=$1 AND invalidated_at IS NOT NULL`, oldRID); n != 1 {
		t.Fatalf("撤回带队人后旧轮次应立即失效，实际 %d", n)
	}
	e.fail(http.MethodPost, "/activities/"+dID+"/rounds", stu2, map[string]any{}, 403, "FORBIDDEN")
	rndNew := e.ok(http.MethodPost, "/activities/"+dID+"/rounds", admin, map[string]any{})
	if str(rndNew["round_id"]) == "" || str(rndNew["round_id"]) == oldRID {
		t.Fatalf("管理员应生成新轮次且不得复用已失效旧轮次: %v", rndNew)
	}
	_ = dv
}

// ---- 测试 5：草稿发布失败整批回滚，不产生空壳活动或部分名单 ----

func TestP0ADraftPublishRollback(t *testing.T) {
	e := newTestEnv(t)
	admin := e.collegeAdmin()

	// A) POST 直接发布名单含外院学生：整批失败，无活动、无名单残留。
	bodyA, _ := e.p0aBodyOn("半成品A", []string{"stu2", "d01"}, 1)
	er := e.fail(http.MethodPost, "/activities", admin, bodyA, 422, "VALIDATION_ERROR")
	if str(er["field"]) != "leader_accounts" {
		t.Errorf("外院名单应报 field=leader_accounts，实际 %v", er["field"])
	}
	if n := p0aCount(e, `SELECT count(*) FROM activities WHERE title=$1`, "半成品A"); n != 0 {
		t.Fatalf("无效名单发布不应创建活动，实际 %d", n)
	}

	// B) POST 直接发布与已有活动同期带队冲突：发布失败后 INSERT 也被回滚。
	bodyX, _ := e.p0aBodyOn("已有带队活动", []string{"s01"}, 1)
	rx := e.ok(http.MethodPost, "/activities", admin, bodyX)
	xID := str(rx["id"])
	bodyB, _ := e.p0aBodyOn("半成品B", []string{"s01", "stu2"}, 1)
	er = e.fail(http.MethodPost, "/activities", admin, bodyB, 409, "TIME_CONFLICT")
	if msg := str(er["message"]); !strings.Contains(msg, "已带队") || !strings.Contains(msg, "已有带队活动") {
		t.Errorf("直接发布冲突提示不完整: %s", msg)
	}
	if n := p0aCount(e, `SELECT count(*) FROM activities WHERE title=$1`, "半成品B"); n != 0 {
		t.Fatalf("冲突发布不应留下空壳活动，实际 %d", n)
	}
	if cur := findActivity(t, e.state(admin), xID); len(p0aLeaders(t, cur)) != 1 || str(cur["status"]) != "published" {
		t.Fatalf("已有活动不应受失败发布影响: %v", cur)
	}

	// C) 草稿不查冲突；草稿发布时按最终名单重新校验并整笔回滚，草稿内容/版本/名单保持不变。
	bodyC, wC := e.p0aBodyOn("草稿冲突回滚", []string{"s01", "stu2"}, 1)
	bodyC["publish"] = false
	rc := e.ok(http.MethodPost, "/activities", admin, bodyC)
	cID, cv := str(rc["id"]), num(rc["version"])
	cur := findActivity(t, e.state(admin), cID)
	if str(cur["status"]) != "draft" || num(cur["version"]) != cv {
		t.Fatalf("草稿创建状态异常: %v", cur)
	}
	p0aAssertAccounts(t, cur, "s01", "stu2")
	er = e.fail(http.MethodPost, "/activities/"+cID+"/actions", admin, map[string]any{"action": "publish", "version": cv}, 409, "TIME_CONFLICT")
	if msg := str(er["message"]); !strings.Contains(msg, "已带队") || !strings.Contains(msg, "已有带队活动") {
		t.Errorf("草稿 actions 发布冲突提示异常: %s", msg)
	}
	cur = findActivity(t, e.state(admin), cID)
	p0aAssertTimes(t, cur, wC, e.loc)
	p0aAssertAccounts(t, cur, "s01", "stu2")
	if str(cur["status"]) != "draft" || num(cur["version"]) != cv {
		t.Fatalf("actions 发布失败后草稿应完整回滚: %v", cur)
	}
	e.fail(http.MethodPatch, "/activities/"+cID, admin, map[string]any{"publish": true, "version": cv}, 409, "TIME_CONFLICT")
	cur = findActivity(t, e.state(admin), cID)
	p0aAssertAccounts(t, cur, "s01", "stu2")
	if str(cur["status"]) != "draft" || num(cur["version"]) != cv {
		t.Fatalf("PATCH 发布失败后草稿应完整回滚: %v", cur)
	}
	// 草稿中调整名单为无冲突集合（草稿保存不查冲突，此处本身也不冲突），再发布成功。
	up := e.ok(http.MethodPatch, "/activities/"+cID, admin, map[string]any{"leader_accounts": []string{"stu2"}, "version": cv})
	cv = num(up["version"])
	cur = findActivity(t, e.state(admin), cID)
	p0aAssertAccounts(t, cur, "stu2")
	if str(cur["status"]) != "draft" {
		t.Fatalf("仅调整草稿名单不应发布: %v", cur)
	}
	pr := e.ok(http.MethodPatch, "/activities/"+cID, admin, map[string]any{"publish": true, "version": cv})
	cur = findActivity(t, e.state(admin), cID)
	p0aAssertTimes(t, cur, wC, e.loc)
	p0aAssertAccounts(t, cur, "stu2")
	if str(cur["status"]) != "published" || str(pr["activity"].(map[string]any)["status"]) != "published" {
		t.Fatalf("调整后草稿发布失败: %v", cur)
	}

	// D) 缺 signup_start 的草稿：actions publish 与 PATCH publish 均拒绝且保留草稿。
	bodyD, wD := e.p0aBodyOn("缺报名开始草稿", []string{"stu2"}, 2)
	delete(bodyD, "signup_start")
	bodyD["publish"] = false
	rd := e.ok(http.MethodPost, "/activities", admin, bodyD)
	dID, dv := str(rd["id"]), num(rd["version"])
	er = e.fail(http.MethodPost, "/activities/"+dID+"/actions", admin, map[string]any{"action": "publish", "version": dv}, 422, "VALIDATION_ERROR")
	if str(er["field"]) != "signup_start" {
		t.Errorf("缺报名开始 actions publish 应报 signup_start，实际 %v", er["field"])
	}
	cur = findActivity(t, e.state(admin), dID)
	if str(cur["status"]) != "draft" || num(cur["version"]) != dv || cur["signup_start"] != nil {
		t.Fatalf("缺 signup_start 发布失败后草稿应保留: %v", cur)
	}
	er = e.fail(http.MethodPatch, "/activities/"+dID, admin, map[string]any{"publish": true, "version": dv}, 422, "VALIDATION_ERROR")
	if str(er["field"]) != "signup_start" {
		t.Errorf("缺报名开始 PATCH publish 应报 signup_start，实际 %v", er["field"])
	}
	cur = findActivity(t, e.state(admin), dID)
	if str(cur["status"]) != "draft" || num(cur["version"]) != dv {
		t.Fatalf("缺 signup_start PATCH 发布失败后草稿应保留: %v", cur)
	}
	e.ok(http.MethodPatch, "/activities/"+dID, admin, map[string]any{"signup_start": e.iso(wD.SignupStart), "publish": true, "version": dv})
	cur = findActivity(t, e.state(admin), dID)
	p0aAssertTimes(t, cur, wD, e.loc)
	p0aAssertAccounts(t, cur, "stu2")
	if str(cur["status"]) != "published" {
		t.Fatalf("补齐 signup_start 后应发布成功: %v", cur)
	}

	// E) 缺带队人的草稿发布报 leader_accounts；夹杂无效账号整批失败不落名单；补派后可发布。
	bodyE, wE := e.p0aBodyOn("缺带队人草稿", []string{}, 3)
	delete(bodyE, "leader_accounts")
	bodyE["publish"] = false
	re := e.ok(http.MethodPost, "/activities", admin, bodyE)
	eID, ev := str(re["id"]), num(re["version"])
	er = e.fail(http.MethodPost, "/activities/"+eID+"/actions", admin, map[string]any{"action": "publish", "version": ev}, 422, "VALIDATION_ERROR")
	if str(er["field"]) != "leader_accounts" {
		t.Errorf("缺带队人 actions publish 应报 leader_accounts，实际 %v", er["field"])
	}
	er = e.fail(http.MethodPatch, "/activities/"+eID, admin, map[string]any{"publish": true, "version": ev}, 422, "VALIDATION_ERROR")
	if str(er["field"]) != "leader_accounts" {
		t.Errorf("缺带队人 PATCH publish 应报 leader_accounts，实际 %v", er["field"])
	}
	er = e.fail(http.MethodPatch, "/activities/"+eID, admin, map[string]any{"publish": true, "leader_accounts": []string{"d01", "stu2"}, "version": ev}, 422, "VALIDATION_ERROR")
	if str(er["field"]) != "leader_accounts" {
		t.Errorf("无效名单草稿发布应报 leader_accounts，实际 %v", er["field"])
	}
	cur = findActivity(t, e.state(admin), eID)
	if str(cur["status"]) != "draft" || num(cur["version"]) != ev || len(p0aLeaders(t, cur)) != 0 {
		t.Fatalf("无效名单发布失败后草稿不应被部分覆盖: %v", cur)
	}
	if n := p0aCount(e, `SELECT count(*) FROM activity_leaders WHERE activity_id=$1`, eID); n != 0 {
		t.Fatalf("发布失败不应写入任何带队人，实际 %d", n)
	}
	// 草稿保存补派带队人后，actions publish 成功并完整回读。
	up = e.ok(http.MethodPatch, "/activities/"+eID, admin, map[string]any{"leader_accounts": []string{"s01"}, "version": ev})
	ev = num(up["version"])
	cur = findActivity(t, e.state(admin), eID)
	p0aAssertAccounts(t, cur, "s01")
	if str(cur["status"]) != "draft" {
		t.Fatalf("补派带队人的草稿保存不应直接发布: %v", cur)
	}
	ar := e.ok(http.MethodPost, "/activities/"+eID+"/actions", admin, map[string]any{"action": "publish", "version": ev})
	if str(ar["status"]) != "published" || num(ar["version"]) != ev+1 {
		t.Fatalf("补派后 actions publish 失败: %v", ar)
	}
	cur = findActivity(t, e.state(admin), eID)
	p0aAssertTimes(t, cur, wE, e.loc)
	p0aAssertAccounts(t, cur, "s01")
	if str(cur["status"]) != "published" {
		t.Fatalf("补派后状态应为 published: %v", cur)
	}
}
