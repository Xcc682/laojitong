package app

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

// ============================================================================
// P0B：带队人审核、报名状态一致性与开场/收尾 —— 集成测试（T13–T24 与 §4.3 状态表）
// 夹具：A 申请人 s04、B/C 两名带队人 s01/s02、D 无关学生 s05，管理员 admin。
// 所有活动使用独立的新时段；测试库由 LJT_TEST_DATABASE_URL 显式指定，不触碰 laoji。
// ============================================================================

type p0bWindow struct {
	SignupStart, Deadline, StartAt, EndAt time.Time
}

func (e *testEnv) p0bWindowOn(day, sh, sm, eh, em int) p0bWindow {
	ss := e.now().Add(-2 * time.Hour).Truncate(time.Second)
	st := e.dayAt(day, sh, sm)
	en := e.dayAt(day, eh, em)
	return p0bWindow{SignupStart: ss, Deadline: st.Add(-30 * time.Minute), StartAt: st, EndAt: en}
}

func (e *testEnv) p0bBody(title string, cap int, leaders []string, w p0bWindow) map[string]any {
	g := seedVenueGeo["A-LIVE1"]
	return map[string]any{
		"title": title, "campus": "紫霄校区", "place": "P0B 测试集合点",
		"task": "完成 P0B 测试区域清扫", "standard": "分区验收合格",
		"notes": "P0B 集成测试活动", "capacity": cap,
		"start_at": e.iso(w.StartAt), "end_at": e.iso(w.EndAt),
		"signup_start": e.iso(w.SignupStart), "deadline": e.iso(w.Deadline),
		"leader_accounts": append([]string{}, leaders...),
		"geo_lat":         g.Lat, "geo_lng": g.Lng, "geo_radius_m": g.RadiusM,
		"attendance_mode": "code", "publish": true,
	}
}

// p0bNewAct 由管理员发布一场活动（day 为相对今天的偏移，起止时刻按分钟给定）。
func (e *testEnv) p0bNewAct(title string, cap int, leaders []string, day, sh, sm, eh, em int) (string, int, p0bWindow) {
	e.t.Helper()
	w := e.p0bWindowOn(day, sh, sm, eh, em)
	r := e.ok(http.MethodPost, "/activities", e.login("admin"), e.p0bBody(title, cap, leaders, w))
	return str(r["id"]), num(r["version"]), w
}

func p0bCount(e *testEnv, sql string, args ...any) int {
	e.t.Helper()
	var n int
	if err := e.app.DB.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		e.t.Fatalf("查询计数失败: %v\nSQL: %s", err, sql)
	}
	return n
}

type p0bEnrollRow struct {
	ID, State, Action   string
	Version             int
	EnrolledAt, EndedAt *time.Time
}

func (e *testEnv) p0bEnroll(actID, studentID string) p0bEnrollRow {
	e.t.Helper()
	var r p0bEnrollRow
	err := e.app.DB.QueryRow(context.Background(), `SELECT id,state,COALESCE(last_action,''),version,enrolled_at,ended_at FROM enrollments WHERE activity_id=$1 AND student_id=$2`, actID, studentID).
		Scan(&r.ID, &r.State, &r.Action, &r.Version, &r.EnrolledAt, &r.EndedAt)
	if isNoRows(err) {
		return p0bEnrollRow{}
	}
	if err != nil {
		e.t.Fatalf("查询报名行失败: %v", err)
	}
	return r
}

func (e *testEnv) p0bRecords(actID, studentID string) int {
	return p0bCount(e, `SELECT count(*) FROM records WHERE activity_id=$1 AND student_id=$2`, actID, studentID)
}

func (e *testEnv) p0bAuditCount(actID, action string) int {
	return p0bCount(e, `SELECT count(*) FROM audit_logs WHERE object_id=$1 AND action=$2`, actID, action)
}

type p0bAudit struct {
	ActorID, ActorName, Action string
	Detail                     map[string]any
}

func (e *testEnv) p0bAudits(actID, action string) []p0bAudit {
	e.t.Helper()
	rows, err := e.app.DB.Query(context.Background(), `SELECT actor_id,actor_name,action,detail FROM audit_logs WHERE object_id=$1 AND action=$2 ORDER BY id`, actID, action)
	if err != nil {
		e.t.Fatalf("查询审计失败: %v", err)
	}
	defer rows.Close()
	var out []p0bAudit
	for rows.Next() {
		var it p0bAudit
		var raw []byte
		if err := rows.Scan(&it.ActorID, &it.ActorName, &it.Action, &raw); err != nil {
			e.t.Fatalf("扫描审计失败: %v", err)
		}
		it.Detail = map[string]any{}
		_ = json.Unmarshal(raw, &it.Detail)
		out = append(out, it)
	}
	if err := rows.Err(); err != nil {
		e.t.Fatalf("读取审计失败: %v", err)
	}
	return out
}

type p0bRes struct {
	Status int
	Body   map[string]any
	Raw    []byte
	Header http.Header
	Err    error
}

// p0bSend 不调用 testing.T，可安全用于并发 goroutine。
func (e *testEnv) p0bSend(method, path, token string, body any) p0bRes {
	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return p0bRes{Err: err}
		}
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, e.srv.URL+"/api/v1"+path, rdr)
	if err != nil {
		return p0bRes{Err: err}
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if method != http.MethodGet && method != http.MethodOptions && body != nil {
		req.Header.Set("Idempotency-Key", newToken())
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return p0bRes{Err: err}
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	out := p0bRes{Status: res.StatusCode, Raw: raw, Header: res.Header}
	_ = json.Unmarshal(raw, &out.Body)
	return out
}

// p0bParallel 让多个请求尽可能同时发出，返回结果顺序与传入一致。
func p0bParallel(fns ...func() p0bRes) []p0bRes {
	out := make([]p0bRes, len(fns))
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i, fn := range fns {
		wg.Add(1)
		go func(i int, fn func() p0bRes) {
			defer wg.Done()
			<-start
			out[i] = fn()
		}(i, fn)
	}
	close(start)
	wg.Wait()
	return out
}

func p0bMustOK(t *testing.T, r p0bRes, what string) map[string]any {
	t.Helper()
	if r.Err != nil {
		t.Fatalf("%s 请求失败: %v", what, r.Err)
	}
	if r.Status != http.StatusOK {
		t.Fatalf("%s 期望 200，实际 %d: %s", what, r.Status, string(r.Raw))
	}
	return r.Body
}

func p0bItems(t *testing.T, resp map[string]any) []map[string]any {
	t.Helper()
	raw, ok := resp["items"].([]any)
	if !ok {
		t.Fatalf("items 应为数组: %v", resp)
	}
	out := make([]map[string]any, 0, len(raw))
	for _, it := range raw {
		out = append(out, it.(map[string]any))
	}
	return out
}

func p0bApply(e *testEnv, actID, token string) map[string]any {
	e.t.Helper()
	return e.ok(http.MethodPut, "/activities/"+actID+"/enrollment", token, map[string]any{"active": true})
}

func p0bReview(e *testEnv, actID, eid, token string, approve bool, version int) map[string]any {
	e.t.Helper()
	return e.ok(http.MethodPost, "/activities/"+actID+"/applications/"+eid, token, map[string]any{"approve": approve, "version": version})
}

type p0bFixture struct {
	e                       *testEnv
	admin, leaderB, leaderC string
	applicant, other        string
	actID                   string
	actVersion              int
}

func p0bSetup(t *testing.T, title string, cap int) *p0bFixture {
	t.Helper()
	e := newTestEnv(t)
	id, v, _ := e.p0bNewAct(title, cap, []string{"s01", "s02"}, 1, 10, 0, 12, 0)
	return &p0bFixture{
		e: e, admin: e.login("admin"), leaderB: e.login("s01"), leaderC: e.login("s02"),
		applicant: e.login("s04"), other: e.login("s05"), actID: id, actVersion: v,
	}
}

// ---- T13/T14：申请只产生待审；同键重放与不同键重复申请幂等；不占名额、不建记录、无快捷签到资格 ----

func TestP0BApplyPendingStateAndReports(t *testing.T) {
	e := newTestEnv(t)
	admin, s01, s04, s05 := e.login("admin"), e.login("s01"), e.login("s04"), e.login("s05")
	id, _, _ := e.p0bNewAct("待审状态与幂等", 2, []string{"s01", "s02"}, 1, 10, 0, 12, 0)

	// §4.3 “无”：未报名学生看到开放信息，joined=false，enrollment_state/action/version 为空；普通学生不读取待审队列数。
	a0 := findActivity(t, e.state(s04), id)
	if a0["joined"] != false || a0["enrollment_state"] != nil || a0["enrollment_action"] != nil || a0["enrollment_version"] != nil || num(a0["count"]) != 0 {
		t.Fatalf("未报名状态展示异常: %v", a0)
	}
	if _, has := a0["pending_count"]; has {
		t.Fatalf("普通学生不应读取 pending_count: %v", a0)
	}
	before := findStudent(t, e.state(s04), "U-S04")

	// 同键重放：第一次真正提交，第二次返回同一回执（Idempotent-Replayed）。
	key := "p0b-apply-key-" + newID("K")
	r1 := e.req(http.MethodPut, "/activities/"+id+"/enrollment", s04, map[string]any{"active": true}, withKey(key))
	if r1.Status != 200 {
		t.Fatalf("首次申请失败: %d %s", r1.Status, string(r1.Raw))
	}
	if r1.Body["ok"] != true || str(r1.Body["activity_id"]) != id || str(r1.Body["enrollment_state"]) != "pending" || str(r1.Body["enrollment_action"]) != "apply" || num(r1.Body["version"]) != 1 || num(r1.Body["count"]) != 0 || r1.Body["joined"] != false || r1.Body["already"] != false {
		t.Fatalf("申请回执不符合待审语义: %v", r1.Body)
	}
	eid, v1 := str(r1.Body["id"]), num(r1.Body["version"])
	r2 := e.req(http.MethodPut, "/activities/"+id+"/enrollment", s04, map[string]any{"active": true}, withKey(key))
	if r2.Status != 200 || str(r2.Body["id"]) != eid || num(r2.Body["version"]) != v1 || r2.Body["already"] != false || r2.Header.Get("Idempotent-Replayed") != "true" {
		t.Fatalf("同键重放应返回原回执: %d %v header=%v", r2.Status, r2.Body, r2.Header)
	}
	if n := p0bCount(e, `SELECT count(*) FROM enrollments WHERE activity_id=$1 AND student_id=$2`, id, "U-S04"); n != 1 {
		t.Fatalf("同键重放后应只有 1 行报名记录，实际 %d", n)
	}
	row := e.p0bEnroll(id, "U-S04")
	if row.ID != eid || row.State != "pending" || row.Action != "apply" || row.Version != 1 || row.EnrolledAt == nil || row.EndedAt != nil {
		t.Fatalf("待审行字段异常: %+v", row)
	}
	if e.p0bRecords(id, "U-S04") != 0 {
		t.Fatal("待审申请不应生成劳动记录")
	}

	// 不同键重复申请：幂等返回 already:true，复用同一行，版本不变、不新增行、不提示新成功。
	r3 := e.ok(http.MethodPut, "/activities/"+id+"/enrollment", s04, map[string]any{"active": true})
	if r3["already"] != true || str(r3["id"]) != eid || num(r3["version"]) != v1 || r3["joined"] != false || str(r3["enrollment_state"]) != "pending" || num(r3["count"]) != 0 {
		t.Fatalf("重复申请应幂等返回 already:true: %v", r3)
	}
	if row = e.p0bEnroll(id, "U-S04"); row.Version != 1 || row.State != "pending" {
		t.Fatalf("重复申请不应递增版本或改变状态: %+v", row)
	}
	if n := p0bCount(e, `SELECT count(*) FROM enrollments WHERE activity_id=$1 AND student_id=$2`, id, "U-S04"); n != 1 {
		t.Fatalf("重复申请后应仍只有 1 行，实际 %d", n)
	}

	// 学生本人状态：pending、joined=false、不占名额、不产生记录；时长不变。
	stA := findActivity(t, e.state(s04), id)
	if stA["joined"] != false || str(stA["enrollment_state"]) != "pending" || str(stA["enrollment_action"]) != "apply" || num(stA["enrollment_version"]) != 1 || num(stA["count"]) != 0 {
		t.Fatalf("待审学生在活动状态中展示异常: %v", stA)
	}
	if len(recordsOf(e.state(s04), id)) != 0 {
		t.Fatal("待审学生在 /state 中不应有本场记录")
	}
	after := findStudent(t, e.state(s04), "U-S04")
	if num(after["minutes"]) != num(before["minutes"]) || p0bCount(e, `SELECT count(*) FROM attendance_events WHERE activity_id=$1`, id) != 0 {
		t.Fatalf("待审不应累计时长或产生考勤: before=%v after=%v", before, after)
	}

	// 带队人与管理员读取 pending_count=1、count=0；无关学生看不到 pending_count。
	for who, tok := range map[string]string{"leader": s01, "admin": admin} {
		act := findActivity(t, e.state(tok), id)
		if num(act["pending_count"]) != 1 || num(act["count"]) != 0 {
			t.Fatalf("%s 读取待审数/正式人数异常: %v", who, act)
		}
	}
	if _, has := findActivity(t, e.state(s05), id)["pending_count"]; has {
		t.Fatal("无关学生不应看到 pending_count")
	}

	// 统计/导出按劳动记录：待审不进入导出人次。
	rep := e.ok(http.MethodGet, "/reports/activities?activity_id="+id+"&format=json", admin, nil)
	if num(rep["total"]) != 0 {
		t.Fatalf("待审申请不应进入活动导出明细: %v", rep)
	}

	// 无快捷签到资格：即使活动已进入签到阶段并发出有效现场码，待审学生仍不能签到。
	e.exec(`UPDATE activities SET status='in', opened_at=$2 WHERE id=$1`, id, e.now())
	rnd := e.ok(http.MethodPost, "/activities/"+id+"/rounds", s01, map[string]any{})
	code := str(rnd["code"])
	if code == "" {
		t.Fatalf("开场后带队人应可发出 6 位现场码: %v", rnd)
	}
	e.fail(http.MethodPost, "/activities/"+id+"/attendance", s04, map[string]any{"kind": "in", "code": code, "method": "manual"}, 403, "NOT_ENROLLED")
	if e.p0bRecords(id, "U-S04") != 0 || p0bCount(e, `SELECT count(*) FROM attendance_events WHERE activity_id=$1`, id) != 0 {
		t.Fatal("待审学生尝试签到不应产生记录或考勤")
	}
}

// ---- T15：审核队列字段最小化、任一带队人通过/拒绝、count 0→1、records 0→1、审计落库 ----

func TestP0BQueueAndApproveReject(t *testing.T) {
	f := p0bSetup(t, "队列与审核", 2)
	e, id := f.e, f.actID
	admin, s01, s02, s04, s05 := f.admin, f.leaderB, f.leaderC, f.applicant, f.other

	aRes := p0bApply(e, id, s04)
	eidA, vA := str(aRes["id"]), num(aRes["version"])
	// 固定先后：把 A 的提交时间提前 1 秒，确保按提交先后（enrolled_at,id）排序可复现。
	e.exec(`UPDATE enrollments SET enrolled_at = enrolled_at - interval '1 second' WHERE id=$1`, eidA)
	dRes := p0bApply(e, id, s05)
	eidD, vD := str(dRes["id"]), num(dRes["version"])

	// 带队人 B 读取队列：仅待审项，不泄露其他活动、学分、定位轨迹、证据或个人劳动记录。
	q := e.ok(http.MethodGet, "/activities/"+id+"/applications", s01, nil)
	items := p0bItems(t, q)
	if len(items) != 2 || str(items[0]["id"]) != eidA || str(items[1]["id"]) != eidD {
		t.Fatalf("队列应按提交先后返回 2 项: %v", q)
	}
	for _, it := range items {
		if len(it) != 6 {
			t.Fatalf("待审项应只含 id/version/name/class_name/account/applied_at，实际 %v", it)
		}
		for _, k := range []string{"id", "version", "name", "class_name", "account", "applied_at"} {
			if _, ok := it[k]; !ok {
				t.Fatalf("待审项缺少字段 %s: %v", k, it)
			}
		}
		for _, k := range []string{"minutes", "credit", "records", "geo", "evidence", "history"} {
			if _, bad := it[k]; bad {
				t.Fatalf("待审项不得返回字段 %s: %v", k, it)
			}
		}
	}
	if str(items[0]["account"]) != "s04" || str(items[0]["class_name"]) != "24会计1班" || str(items[0]["name"]) == "" || str(items[0]["applied_at"]) == "" {
		t.Fatalf("申请人身份字段不完整: %v", items[0])
	}
	if num(q["pending_count"]) != 2 || num(q["count"]) != 0 || num(q["capacity"]) != 2 {
		t.Fatalf("队列计数异常: %v", q)
	}
	actInfo, _ := q["activity"].(map[string]any)
	if len(actInfo) != 6 || str(actInfo["id"]) != id || str(actInfo["status"]) != "published" || num(actInfo["version"]) != f.actVersion || str(actInfo["title"]) == "" || str(actInfo["start_at"]) == "" || str(actInfo["end_at"]) == "" {
		t.Fatalf("队列附带活动摘要异常: %v", actInfo)
	}
	// 另一名带队人 C 共享同一队列；管理员只读可见；无关学生不可读。
	qC := e.ok(http.MethodGet, "/activities/"+id+"/applications", s02, nil)
	if len(p0bItems(t, qC)) != 2 || num(qC["pending_count"]) != 2 {
		t.Fatalf("带队人 C 应看到同一待审队列: %v", qC)
	}
	qAdmin := e.ok(http.MethodGet, "/activities/"+id+"/applications", admin, nil)
	if len(p0bItems(t, qAdmin)) != 2 {
		t.Fatalf("同院管理员应只读查看队列: %v", qAdmin)
	}
	e.fail(http.MethodGet, "/activities/"+id+"/applications", s05, nil, 403, "FORBIDDEN")
	// 带队人与管理员在 state 中读取 pending_count 与 count。
	for who, tok := range map[string]string{"leaderB": s01, "leaderC": s02, "admin": admin} {
		a := findActivity(t, e.state(tok), id)
		if num(a["pending_count"]) != 2 || num(a["count"]) != 0 {
			t.Fatalf("%s 的 state 计数异常: %v", who, a)
		}
	}

	// B 通过 A：待审减一，正式人数 0→1，生成唯一记录与初始历史，并写审计（审批人/申请版本/处理时间）。
	ar := p0bReview(e, id, eidA, s01, true, vA)
	recIDA := str(ar["record_id"])
	if ar["ok"] != true || str(ar["enrollment_state"]) != "active" || str(ar["enrollment_action"]) != "approve" || num(ar["pending_count"]) != 1 || num(ar["count"]) != 1 || num(ar["version"]) != vA+1 || recIDA == "" {
		t.Fatalf("通过回执异常: %v", ar)
	}
	rowA := e.p0bEnroll(id, "U-S04")
	if rowA.State != "active" || rowA.Action != "approve" || rowA.Version != vA+1 || rowA.EndedAt != nil {
		t.Fatalf("通过后报名行异常: %+v", rowA)
	}
	if e.p0bRecords(id, "U-S04") != 1 {
		t.Fatalf("通过后应恰好创建 1 条记录，实际 %d", e.p0bRecords(id, "U-S04"))
	}
	var dbRecID, recStatus, recCompletion, recEnrollID, recTerm string
	if err := e.app.DB.QueryRow(context.Background(), `SELECT id,status,completion,enrollment_id,term_id FROM records WHERE activity_id=$1 AND student_id='U-S04'`, id).Scan(&dbRecID, &recStatus, &recCompletion, &recEnrollID, &recTerm); err != nil {
		t.Fatalf("读取新记录失败: %v", err)
	}
	if dbRecID != recIDA || recStatus != "active" || recCompletion != "pending" || recEnrollID != eidA || recTerm == "" {
		t.Fatalf("新记录字段异常: id=%s status=%s completion=%s enroll=%s term=%s", dbRecID, recStatus, recCompletion, recEnrollID, recTerm)
	}
	var histTotal int
	var hist0Actor, hist0Action, hist0Note string
	if err := e.app.DB.QueryRow(context.Background(), `SELECT count(*), COALESCE(min(actor),''), COALESCE(min(action),''), COALESCE(min(note),'') FROM record_history WHERE record_id=$1`, recIDA).Scan(&histTotal, &hist0Actor, &hist0Action, &hist0Note); err != nil {
		t.Fatalf("读取记录历史失败: %v", err)
	}
	if histTotal != 1 || hist0Action != "报名审核" || !strings.Contains(hist0Note, "通过") || !strings.Contains(hist0Note, "1") {
		t.Fatalf("通过后应有一条初始记录历史（含审批说明）: count=%d actor=%s action=%s note=%s", histTotal, hist0Actor, hist0Action, hist0Note)
	}
	audits := e.p0bAudits(id, "enrollment_review")
	if len(audits) != 1 {
		t.Fatalf("通过后应有 1 条审核审计，实际 %d", len(audits))
	}
	ad := audits[0]
	if ad.ActorID != "U-S01" || ad.ActorName != hist0Actor || str(ad.Detail["approver_id"]) != "U-S01" || str(ad.Detail["approver_name"]) != ad.ActorName ||
		num(ad.Detail["application_version"]) != vA || str(ad.Detail["result"]) != "active" || str(ad.Detail["decision"]) != "approve" ||
		str(ad.Detail["enrollment_id"]) != eidA || str(ad.Detail["record_id"]) != recIDA || str(ad.Detail["student_id"]) != "U-S04" {
		t.Fatalf("审核审计内容不完整: %+v detail=%v", ad, ad.Detail)
	}
	if _, err := time.Parse(time.RFC3339, str(ad.Detail["processed_at"])); err != nil {
		t.Fatalf("审计处理时间格式异常: %v", ad.Detail["processed_at"])
	}

	// 通过后：A 显示已报名；队列只剩 D；count=1 且记录恰一条。
	stA := findActivity(t, e.state(s04), id)
	if stA["joined"] != true || str(stA["enrollment_state"]) != "active" || str(stA["enrollment_action"]) != "approve" || num(stA["enrollment_version"]) != vA+1 || num(stA["count"]) != 1 {
		t.Fatalf("通过后申请人活动状态异常: %v", stA)
	}
	recsA := recordsOf(e.state(s04), id)
	if len(recsA) != 1 || str(recsA[0]["id"]) != recIDA || str(recsA[0]["status"]) != "active" || str(recsA[0]["completion"]) != "pending" || len(recsA[0]["history"].([]any)) != 1 {
		t.Fatalf("通过后申请人记录异常: %v", recsA)
	}
	q2 := e.ok(http.MethodGet, "/activities/"+id+"/applications", s01, nil)
	if items = p0bItems(t, q2); len(items) != 1 || str(items[0]["id"]) != eidD || num(q2["pending_count"]) != 1 || num(q2["count"]) != 1 {
		t.Fatalf("通过后队列应只剩 D: %v", q2)
	}
	// 重复申请幂等：已 active，joined=true、不再生成记录。
	again := e.ok(http.MethodPut, "/activities/"+id+"/enrollment", s04, map[string]any{"active": true})
	if again["already"] != true || again["joined"] != true || str(again["enrollment_state"]) != "active" || num(again["count"]) != 1 || str(again["id"]) != eidA {
		t.Fatalf("已通过后重复申请应幂等返回 already:true: %v", again)
	}
	if e.p0bRecords(id, "U-S04") != 1 {
		t.Fatal("重复申请不应重复创建记录")
	}

	// C 拒绝 D：待审清零，正式人数不变，不建记录。
	rr := p0bReview(e, id, eidD, s02, false, vD)
	if rr["ok"] != true || str(rr["enrollment_state"]) != "rejected" || str(rr["enrollment_action"]) != "reject" || num(rr["pending_count"]) != 0 || num(rr["count"]) != 1 || num(rr["version"]) != vD+1 {
		t.Fatalf("拒绝回执异常: %v", rr)
	}
	if _, has := rr["record_id"]; has {
		t.Fatalf("拒绝不应返回 record_id: %v", rr)
	}
	rowD := e.p0bEnroll(id, "U-S05")
	if rowD.State != "rejected" || rowD.Action != "reject" || rowD.Version != vD+1 || rowD.EndedAt == nil {
		t.Fatalf("拒绝后报名行异常: %+v", rowD)
	}
	if e.p0bRecords(id, "U-S05") != 0 {
		t.Fatal("拒绝不应生成劳动记录")
	}
	stD := findActivity(t, e.state(s05), id)
	if stD["joined"] != false || str(stD["enrollment_state"]) != "rejected" || str(stD["enrollment_action"]) != "reject" || num(stD["enrollment_version"]) != vD+1 || num(stD["count"]) != 1 {
		t.Fatalf("被拒学生活动状态异常: %v", stD)
	}
	if len(recordsOf(e.state(s05), id)) != 0 {
		t.Fatal("被拒学生在 /state 中不应有本场记录")
	}
	q3 := e.ok(http.MethodGet, "/activities/"+id+"/applications", s01, nil)
	if items = p0bItems(t, q3); len(items) != 0 || num(q3["pending_count"]) != 0 || num(q3["count"]) != 1 {
		t.Fatalf("全部处理后队列应为空数组: %v", q3)
	}
	audits = e.p0bAudits(id, "enrollment_review")
	if len(audits) != 2 {
		t.Fatalf("应有 2 条审核审计，实际 %d", len(audits))
	}
	rd := audits[1]
	if rd.ActorID != "U-S02" || str(rd.Detail["approver_id"]) != "U-S02" || str(rd.Detail["result"]) != "rejected" || str(rd.Detail["decision"]) != "reject" || num(rd.Detail["application_version"]) != vD || num(rd.Detail["version"]) != vD+1 {
		t.Fatalf("拒绝审计内容异常: %+v detail=%v", rd, rd.Detail)
	}
	if _, has := rd.Detail["record_id"]; has {
		t.Fatalf("拒绝审计不应带 record_id: %v", rd.Detail)
	}
	// 导出口径：仅 1 条正式记录（A），被拒者不计入人次。
	rep := e.ok(http.MethodGet, "/reports/activities?activity_id="+id+"&format=json", admin, nil)
	if num(rep["total"]) != 1 {
		t.Fatalf("导出明细应只有 1 条正式记录，实际 %v", rep["total"])
	}
	rowRep := rep["rows"].([]any)[0].(map[string]any)
	if str(rowRep["student_id"]) != "U-S04" || str(rowRep["activity_id"]) != id {
		t.Fatalf("导出明细主体异常: %v", rowRep)
	}
}

// ---- T16：拒绝后重申、撤回后重申：版本递增，旧请求不能通过/不能撤回新申请 ----

func TestP0BReapplyAndWithdrawVersions(t *testing.T) {
	f := p0bSetup(t, "重申与撤回版本", 3)
	e, id := f.e, f.actID
	B, C, A, D := f.leaderB, f.leaderC, f.applicant, f.other

	// A 申请 v1 → 拒绝为 v2（未通过）。
	ar := p0bApply(e, id, A)
	eidA, v1 := str(ar["id"]), num(ar["version"])
	rej := p0bReview(e, id, eidA, B, false, v1)
	if str(rej["enrollment_state"]) != "rejected" || num(rej["version"]) != 2 || num(rej["pending_count"]) != 0 || num(rej["count"]) != 0 {
		t.Fatalf("拒绝回执异常: %v", rej)
	}
	row := e.p0bEnroll(id, "U-S04")
	if row.State != "rejected" || row.Action != "reject" || row.Version != 2 || row.EndedAt == nil {
		t.Fatalf("拒绝后行异常: %+v", row)
	}
	st := findActivity(t, e.state(A), id)
	if st["joined"] != false || str(st["enrollment_state"]) != "rejected" || str(st["enrollment_action"]) != "reject" || num(st["enrollment_version"]) != 2 || e.p0bRecords(id, "U-S04") != 0 {
		t.Fatalf("未通过展示异常: %v", st)
	}

	// 重新申请：复用同一行，pending/apply，版本 3。
	re := p0bApply(e, id, A)
	if str(re["id"]) != eidA || num(re["version"]) != v1+2 || re["already"] != false || str(re["enrollment_state"]) != "pending" || str(re["enrollment_action"]) != "apply" || re["joined"] != false || num(re["count"]) != 0 {
		t.Fatalf("拒绝后重申回执异常: %v", re)
	}
	if row = e.p0bEnroll(id, "U-S04"); row.State != "pending" || row.Action != "apply" || row.Version != 3 || row.EndedAt != nil {
		t.Fatalf("重申后行异常: %+v", row)
	}
	// 旧版本（1/2）通过请求必须失败，且不改变状态、不建记录。
	e.fail(http.MethodPost, "/activities/"+id+"/applications/"+eidA, B, map[string]any{"approve": true, "version": v1}, 409, "STALE_VERSION")
	e.fail(http.MethodPost, "/activities/"+id+"/applications/"+eidA, B, map[string]any{"approve": true, "version": v1 + 1}, 409, "STALE_VERSION")
	if row = e.p0bEnroll(id, "U-S04"); row.State != "pending" || row.Version != 3 || e.p0bRecords(id, "U-S04") != 0 {
		t.Fatalf("旧版本审核不得改变新申请: %+v", row)
	}
	okA := p0bReview(e, id, eidA, B, true, 3)
	if str(okA["enrollment_state"]) != "active" || num(okA["version"]) != 4 || num(okA["count"]) != 1 || num(okA["pending_count"]) != 0 || e.p0bRecords(id, "U-S04") != 1 {
		t.Fatalf("新版本通过异常: %v", okA)
	}
	if row = e.p0bEnroll(id, "U-S04"); row.State != "active" || row.Action != "approve" || row.Version != 4 || row.EndedAt != nil {
		t.Fatalf("通过后行异常: %+v", row)
	}

	// D 申请 v1 → 待审撤回（withdraw）为 left v2，不删记录、不建记录。
	dr := p0bApply(e, id, D)
	eidD, vD1 := str(dr["id"]), num(dr["version"])
	wd := e.ok(http.MethodPut, "/activities/"+id+"/enrollment", D, map[string]any{"active": false, "expected_state": "pending", "version": vD1})
	if wd["ok"] != true || str(wd["enrollment_state"]) != "left" || str(wd["enrollment_action"]) != "withdraw" || num(wd["version"]) != 2 || num(wd["count"]) != 1 || wd["joined"] != false || wd["already"] != false || str(wd["id"]) != eidD {
		t.Fatalf("待审撤回回执异常: %v", wd)
	}
	rowD := e.p0bEnroll(id, "U-S05")
	if rowD.State != "left" || rowD.Action != "withdraw" || rowD.Version != 2 || rowD.EndedAt == nil || e.p0bRecords(id, "U-S05") != 0 {
		t.Fatalf("待审撤回后行异常: %+v", rowD)
	}
	stD := findActivity(t, e.state(D), id)
	if stD["joined"] != false || str(stD["enrollment_state"]) != "left" || str(stD["enrollment_action"]) != "withdraw" || num(stD["enrollment_version"]) != 2 || num(stD["count"]) != 1 || len(recordsOf(e.state(D), id)) != 0 {
		t.Fatalf("已撤回展示异常: %v", stD)
	}
	if n := e.p0bAuditCount(id, "enrollment_withdraw"); n != 1 {
		t.Fatalf("撤回应写 1 条审计，实际 %d", n)
	}

	// 撤回后重申：版本 3，pending/apply；旧撤回（v1/v2）不得取消新申请。
	reD := p0bApply(e, id, D)
	if str(reD["id"]) != eidD || num(reD["version"]) != 3 || reD["already"] != false || str(reD["enrollment_state"]) != "pending" {
		t.Fatalf("撤回后重申回执异常: %v", reD)
	}
	e.fail(http.MethodPut, "/activities/"+id+"/enrollment", D, map[string]any{"active": false, "expected_state": "pending", "version": vD1}, 409, "STALE_VERSION")
	e.fail(http.MethodPut, "/activities/"+id+"/enrollment", D, map[string]any{"active": false, "version": 2}, 409, "STALE_VERSION")
	e.fail(http.MethodPost, "/activities/"+id+"/applications/"+eidD, C, map[string]any{"approve": true, "version": vD1}, 409, "STALE_VERSION")
	e.fail(http.MethodPost, "/activities/"+id+"/applications/"+eidD, C, map[string]any{"approve": true, "version": 2}, 409, "STALE_VERSION")
	if rowD = e.p0bEnroll(id, "U-S05"); rowD.State != "pending" || rowD.Action != "apply" || rowD.Version != 3 || e.p0bRecords(id, "U-S05") != 0 {
		t.Fatalf("旧请求不得改变新申请: %+v", rowD)
	}
	okD := p0bReview(e, id, eidD, C, true, 3)
	if str(okD["enrollment_state"]) != "active" || num(okD["version"]) != 4 || num(okD["count"]) != 2 || num(okD["pending_count"]) != 0 {
		t.Fatalf("撤回复申通过异常: %v", okD)
	}
	if e.p0bRecords(id, "U-S05") != 1 {
		t.Fatalf("新申请通过后应恰好 1 条记录，实际 %d", e.p0bRecords(id, "U-S05"))
	}
	// 旧版本请求均未产生审核审计：仅 A 拒绝、A 通过、D 通过 3 条。
	if n := e.p0bAuditCount(id, "enrollment_review"); n != 3 {
		t.Fatalf("审核审计应恰好 3 条，实际 %d", n)
	}
}

// ---- T17：无关学生、外院、已撤权者、管理员、旧 host/audit、本人审批均失败，名单与记录不变 ----

func TestP0BPermissionsAndRevocation(t *testing.T) {
	f := p0bSetup(t, "审批权限与撤权", 5)
	e, id := f.e, f.actID
	admin, B, C, host, audit := f.admin, f.leaderB, f.leaderC, e.login("host"), e.login("audit")
	unrelated, d01, applicant := f.other, e.login("d01"), f.applicant

	ar := p0bApply(e, id, applicant)
	eidA, vA := str(ar["id"]), num(ar["version"])

	// 各类越权尝试：均失败，申请保持 pending v1，无记录、无审核审计。
	try := func(who, tok string, body map[string]any) {
		e.fail(http.MethodPost, "/activities/"+id+"/applications/"+eidA, tok, body, 403, "FORBIDDEN")
	}
	try("无关学生通过", unrelated, map[string]any{"approve": true, "version": vA})
	try("无关学生拒绝", unrelated, map[string]any{"approve": false, "version": vA})
	try("外院学生通过", d01, map[string]any{"approve": true, "version": vA})
	try("管理员通过", admin, map[string]any{"approve": true, "version": vA})
	try("管理员拒绝", admin, map[string]any{"approve": false, "version": vA})
	try("旧host通过", host, map[string]any{"approve": true, "version": vA})
	try("审核人通过", audit, map[string]any{"approve": true, "version": vA})
	try("申请人自审", applicant, map[string]any{"approve": true, "version": vA})

	// 无权限读取报名明细：无关学生、外院、旧 host、审核人、申请人本人均 403；管理员可只读。
	for _, tok := range []string{unrelated, d01, host, audit, applicant} {
		e.fail(http.MethodGet, "/activities/"+id+"/applications", tok, nil, 403, "FORBIDDEN")
	}
	if q := e.ok(http.MethodGet, "/activities/"+id+"/applications", admin, nil); len(p0bItems(t, q)) != 1 || num(q["pending_count"]) != 1 {
		t.Fatalf("管理员只读队列异常: %v", q)
	}
	// 外院学生不能直接申请本院活动（不可见）。
	e.fail(http.MethodPut, "/activities/"+id+"/enrollment", d01, map[string]any{"active": true}, 404, "NOT_FOUND")
	if n := p0bCount(e, `SELECT count(*) FROM enrollments WHERE activity_id=$1 AND student_id='U-D01'`, id); n != 0 {
		t.Fatal("外院学生不应产生报名行")
	}
	if row := e.p0bEnroll(id, "U-S04"); row.State != "pending" || row.Version != vA || e.p0bRecords(id, "U-S04") != 0 || e.p0bAuditCount(id, "enrollment_review") != 0 {
		t.Fatalf("越权失败后申请/记录/审计不应变化: %+v", row)
	}

	// 管理员撤权 B（只保留 C）：撤权立即生效，旧带队人不能再取队列或审批。
	rm := e.ok(http.MethodPut, "/activities/"+id+"/leader", admin, map[string]any{"accounts": []string{"s02"}, "version": f.actVersion})
	if num(rm["version"]) != f.actVersion+1 {
		t.Fatalf("撤权后活动版本异常: %v", rm)
	}
	if findActivity(t, e.state(B), id)["leading"] != false || findActivity(t, e.state(C), id)["leading"] != true {
		t.Fatal("撤权后 leading 标志不正确")
	}
	e.fail(http.MethodGet, "/activities/"+id+"/applications", B, nil, 403, "FORBIDDEN")
	try("撤权者通过", B, map[string]any{"approve": true, "version": vA})
	try("撤权者拒绝", B, map[string]any{"approve": false, "version": vA})
	if q := e.ok(http.MethodGet, "/activities/"+id+"/applications", C, nil); len(p0bItems(t, q)) != 1 || str(p0bItems(t, q)[0]["id"]) != eidA {
		t.Fatalf("在任带队人 C 应仍可读取队列: %v", q)
	}

	// 不能审核本人：直接为在任带队人 C（U-S02）注入一条本场待审行，C 通过/拒绝自己均 403。
	selfID := "E-SELF-P0B"
	e.exec(`INSERT INTO enrollments(id,activity_id,student_id,state,last_action,enrolled_at,version) VALUES($1,$2,'U-S02','pending','apply',$3,1)`, selfID, id, e.now())
	e.fail(http.MethodPost, "/activities/"+id+"/applications/"+selfID, C, map[string]any{"approve": true, "version": 1}, 403, "FORBIDDEN")
	e.fail(http.MethodPost, "/activities/"+id+"/applications/"+selfID, C, map[string]any{"approve": false, "version": 1}, 403, "FORBIDDEN")
	if row := e.p0bEnroll(id, "U-S02"); row.State != "pending" || row.Version != 1 || e.p0bRecords(id, "U-S02") != 0 {
		t.Fatalf("本人审批失败不应改动申请: %+v", row)
	}
	if row := e.p0bEnroll(id, "U-S04"); row.State != "pending" || row.Version != vA || e.p0bRecords(id, "U-S04") != 0 || e.p0bAuditCount(id, "enrollment_review") != 0 {
		t.Fatalf("失败尝试后原申请/记录/审计不应变化: %+v", row)
	}

	// 在任带队人 C 通过 A 仍成功；仅 A 生成记录与审计，本人待审行保持原样。
	ar2 := p0bReview(e, id, eidA, C, true, vA)
	if str(ar2["enrollment_state"]) != "active" || num(ar2["count"]) != 1 || num(ar2["pending_count"]) != 1 || str(ar2["record_id"]) == "" {
		t.Fatalf("撤权后由新任带队人审批应成功: %v", ar2)
	}
	if row := e.p0bEnroll(id, "U-S04"); row.State != "active" || row.Action != "approve" || row.Version != vA+1 || e.p0bRecords(id, "U-S04") != 1 {
		t.Fatalf("通过后 A 行异常: %+v", row)
	}
	if row := e.p0bEnroll(id, "U-S02"); row.State != "pending" || row.Version != 1 || e.p0bRecords(id, "U-S02") != 0 {
		t.Fatalf("本人待审行不应被改动: %+v", row)
	}
	audits := e.p0bAudits(id, "enrollment_review")
	if len(audits) != 1 || audits[0].ActorID != "U-S02" || str(audits[0].Detail["approver_id"]) != "U-S02" || str(audits[0].Detail["enrollment_id"]) != eidA {
		t.Fatalf("仅成功审批应写 1 条审计: %+v", audits)
	}
	if n := p0bCount(e, `SELECT count(*) FROM records WHERE activity_id=$1`, id); n != 1 {
		t.Fatalf("本场应只有 1 条正式记录，实际 %d", n)
	}
}

// ---- T18：双人并发审批同一申请（都通过 / 一通过一拒绝）：只提交一次，另一端 STALE_VERSION，审计准确 ----

func TestP0BConcurrentReviewSameApplication(t *testing.T) {
	f := p0bSetup(t, "双人并发审批", 5)
	e, id := f.e, f.actID
	B, C, A, D := f.leaderB, f.leaderC, f.applicant, f.other

	// 场景 1：B、C 同时通过同一申请。
	ar := p0bApply(e, id, A)
	eidA, vA := str(ar["id"]), num(ar["version"])
	res := p0bParallel(
		func() p0bRes {
			return e.p0bSend(http.MethodPost, "/activities/"+id+"/applications/"+eidA, B, map[string]any{"approve": true, "version": vA})
		},
		func() p0bRes {
			return e.p0bSend(http.MethodPost, "/activities/"+id+"/applications/"+eidA, C, map[string]any{"approve": true, "version": vA})
		},
	)
	winIdx, loseCode := -1, ""
	for i, r := range res {
		if r.Err != nil {
			t.Fatalf("并发通过请求 %d 失败: %v", i, r.Err)
		}
		switch r.Status {
		case 200:
			if winIdx >= 0 {
				t.Fatalf("同一申请并发通过只能成功一次: %v", res)
			}
			winIdx = i
		case 409:
			loseCode = str(r.Body["code"])
			if !strings.Contains(str(r.Body["message"]), "刷新") && !strings.Contains(str(r.Body["message"]), "处理") {
				t.Errorf("失败端提示应说明已处理/需刷新: %v", r.Body)
			}
		default:
			t.Fatalf("并发通过出现非预期响应: %d %s", r.Status, string(r.Raw))
		}
	}
	if winIdx < 0 || loseCode != "STALE_VERSION" {
		t.Fatalf("并发通过结果应为 1 成功 1 STALE_VERSION，实际 %v", res)
	}
	winUID, winName := "U-S01", ""
	if winIdx == 1 {
		winUID = "U-S02"
	}
	winName = str(findStudent(t, e.state(f.admin), winUID)["name"])
	wb := res[winIdx].Body
	if str(wb["enrollment_state"]) != "active" || num(wb["version"]) != vA+1 || num(wb["count"]) != 1 || num(wb["pending_count"]) != 0 || str(wb["record_id"]) == "" {
		t.Fatalf("胜出方回执异常: %v", wb)
	}
	if row := e.p0bEnroll(id, "U-S04"); row.State != "active" || row.Action != "approve" || row.Version != vA+1 || e.p0bRecords(id, "U-S04") != 1 {
		t.Fatalf("并发通过后数据库应恰好一条 active 与一条记录: %+v", row)
	}
	audits := e.p0bAudits(id, "enrollment_review")
	if len(audits) != 1 || audits[0].ActorID != winUID || str(audits[0].Detail["approver_id"]) != winUID || str(audits[0].Detail["approver_name"]) != winName || str(audits[0].Detail["result"]) != "active" || num(audits[0].Detail["application_version"]) != vA {
		t.Fatalf("并发通过审计应只记录胜出方一次: %+v", audits)
	}
	// 输家以旧版本重放仍失败，不重复提交、不再写审计。
	loseTok := B
	if winIdx == 0 {
		loseTok = C
	}
	e.fail(http.MethodPost, "/activities/"+id+"/applications/"+eidA, loseTok, map[string]any{"approve": true, "version": vA}, 409, "STALE_VERSION")
	if e.p0bRecords(id, "U-S04") != 1 || len(e.p0bAudits(id, "enrollment_review")) != 1 {
		t.Fatal("旧版本重放不得重复提交")
	}

	// 场景 2：B 通过、C 拒绝同一申请并发：只提交一次，最终状态与审计一致。
	dr := p0bApply(e, id, D)
	eidD, vD := str(dr["id"]), num(dr["version"])
	res2 := p0bParallel(
		func() p0bRes {
			return e.p0bSend(http.MethodPost, "/activities/"+id+"/applications/"+eidD, B, map[string]any{"approve": true, "version": vD})
		},
		func() p0bRes {
			return e.p0bSend(http.MethodPost, "/activities/"+id+"/applications/"+eidD, C, map[string]any{"approve": false, "version": vD})
		},
	)
	win2 := -1
	stale2 := 0
	for i, r := range res2 {
		if r.Err != nil {
			t.Fatalf("并发通过/拒绝请求 %d 失败: %v", i, r.Err)
		}
		if r.Status == 200 {
			if win2 >= 0 {
				t.Fatalf("同一申请并发处理只能成功一次: %v", res2)
			}
			win2 = i
		} else if r.Status == 409 && str(r.Body["code"]) == "STALE_VERSION" {
			stale2++
		} else {
			t.Fatalf("并发通过/拒绝出现非预期响应: %d %s", r.Status, string(r.Raw))
		}
	}
	if win2 < 0 || stale2 != 1 {
		t.Fatalf("并发通过/拒绝应为 1 成功 1 STALE_VERSION: %v", res2)
	}
	rowD := e.p0bEnroll(id, "U-S05")
	audits = e.p0bAudits(id, "enrollment_review")
	if len(audits) != 2 {
		t.Fatalf("两次申请各提交一次应共 2 条审核审计，实际 %d", len(audits))
	}
	last := audits[1]
	if win2 == 0 { // 通过胜出
		if str(res2[0].Body["enrollment_state"]) != "active" || rowD.State != "active" || rowD.Action != "approve" || rowD.Version != vD+1 || e.p0bRecords(id, "U-S05") != 1 {
			t.Fatalf("通过胜出时状态不一致: resp=%v row=%+v", res2[0].Body, rowD)
		}
		wantUID, wantResult, wantDecision := "U-S01", "active", "approve"
		_, hasRec := last.Detail["record_id"]
		if last.ActorID != wantUID || str(last.Detail["result"]) != wantResult || str(last.Detail["decision"]) != wantDecision || !hasRec {
			t.Fatalf("通过胜出审计异常: %+v detail=%v", last, last.Detail)
		}
		if num(findActivity(t, e.state(D), id)["count"]) != 2 {
			t.Fatal("通过胜出后正式人数应为 2")
		}
	} else { // 拒绝胜出
		if str(res2[1].Body["enrollment_state"]) != "rejected" || rowD.State != "rejected" || rowD.Action != "reject" || rowD.Version != vD+1 || rowD.EndedAt == nil || e.p0bRecords(id, "U-S05") != 0 {
			t.Fatalf("拒绝胜出时状态不一致: resp=%v row=%+v", res2[1].Body, rowD)
		}
		if last.ActorID != "U-S02" || str(last.Detail["result"]) != "rejected" || str(last.Detail["decision"]) != "reject" {
			t.Fatalf("拒绝胜出审计异常: %+v detail=%v", last, last.Detail)
		}
		if _, has := last.Detail["record_id"]; has {
			t.Fatalf("拒绝审计不应带 record_id: %v", last.Detail)
		}
		if num(findActivity(t, e.state(D), id)["count"]) != 1 {
			t.Fatal("拒绝胜出后正式人数应仍为 1")
		}
	}
	if win2 == 1 {
		if _, has := res2[1].Body["record_id"]; has {
			t.Fatal("拒绝胜出时不应有 record_id")
		}
	}
	// 输家旧版本重放仍 STALE_VERSION，不改变最终状态或审计。
	lose2Tok := C
	if win2 == 1 {
		lose2Tok = B
	}
	e.fail(http.MethodPost, "/activities/"+id+"/applications/"+eidD, lose2Tok, map[string]any{"approve": win2 == 1, "version": vD}, 409, "STALE_VERSION")
	if len(e.p0bAudits(id, "enrollment_review")) != 2 {
		t.Fatal("旧版本重放不得追加审核审计")
	}
}

// ---- T19：最后 1 个名额，多份待审并发通过：仅一名成功，其余 FULL，无超额与重复记录；剩余待审保留待处理 ----

func TestP0BConcurrentLastSeat(t *testing.T) {
	f := p0bSetup(t, "最后名额并发", 1)
	e, id := f.e, f.actID
	B, C := f.leaderB, f.leaderC
	type applicant struct {
		tok    string
		uid    string
		eid    string
		ver    int
		active bool
	}
	list := []applicant{
		{tok: e.login("s04"), uid: "U-S04"},
		{tok: e.login("s05"), uid: "U-S05"},
		{tok: e.login("s06"), uid: "U-S06"},
	}
	for i := range list {
		r := p0bApply(e, id, list[i].tok)
		list[i].eid, list[i].ver = str(r["id"]), num(r["version"])
	}
	if num(findActivity(t, e.state(f.admin), id)["pending_count"]) != 3 || num(findActivity(t, e.state(f.admin), id)["count"]) != 0 {
		t.Fatal("3 份待审申请不应占用名额")
	}

	res := p0bParallel(
		func() p0bRes {
			return e.p0bSend(http.MethodPost, "/activities/"+id+"/applications/"+list[0].eid, B, map[string]any{"approve": true, "version": list[0].ver})
		},
		func() p0bRes {
			return e.p0bSend(http.MethodPost, "/activities/"+id+"/applications/"+list[1].eid, C, map[string]any{"approve": true, "version": list[1].ver})
		},
		func() p0bRes {
			return e.p0bSend(http.MethodPost, "/activities/"+id+"/applications/"+list[2].eid, B, map[string]any{"approve": true, "version": list[2].ver})
		},
	)
	winner, okN, fullN := -1, 0, 0
	for i, r := range res {
		if r.Err != nil {
			t.Fatalf("并发通过 %d 请求失败: %v", i, r.Err)
		}
		switch r.Status {
		case 200:
			okN++
			winner = i
			if str(r.Body["enrollment_state"]) != "active" || num(r.Body["count"]) != 1 || num(r.Body["pending_count"]) != 2 || num(r.Body["version"]) != list[i].ver+1 || str(r.Body["record_id"]) == "" {
				t.Fatalf("最后名额胜出回执异常: %v", r.Body)
			}
			list[i].active = true
		case 409:
			if str(r.Body["code"]) != "FULL" || num(r.Body["count"]) != 1 || num(r.Body["capacity"]) != 1 {
				t.Fatalf("最后名额失败端应返回 FULL 及名额信息: %v", r.Body)
			}
			fullN++
		default:
			t.Fatalf("最后名额并发出现非预期响应: %d %s", r.Status, string(r.Raw))
		}
	}
	if okN != 1 || fullN != 2 || winner < 0 {
		t.Fatalf("最后 1 席并发应 1 成功 2 满员，实际 %d/%d", okN, fullN)
	}
	// 数据库：仅 1 条 active、1 条正式记录；失败方仍为 pending 原版本，等待明确处理。
	activeRows := p0bCount(e, `SELECT count(*) FROM enrollments WHERE activity_id=$1 AND state='active'`, id)
	if activeRows != 1 || p0bCount(e, `SELECT count(*) FROM records WHERE activity_id=$1`, id) != 1 || p0bCount(e, `SELECT count(*) FROM enrollments WHERE activity_id=$1 AND state='pending'`, id) != 2 {
		t.Fatalf("并发后计数异常: active=%d records=%d pending=%d", activeRows, p0bCount(e, `SELECT count(*) FROM records WHERE activity_id=$1`, id), p0bCount(e, `SELECT count(*) FROM enrollments WHERE activity_id=$1 AND state='pending'`, id))
	}
	for i, a := range list {
		row := e.p0bEnroll(id, a.uid)
		if i == winner {
			if row.State != "active" || row.Action != "approve" || row.Version != a.ver+1 || e.p0bRecords(id, a.uid) != 1 {
				t.Fatalf("胜出学生行/记录异常: %+v", row)
			}
			st := findActivity(t, e.state(a.tok), id)
			if st["joined"] != true || num(st["count"]) != 1 || str(st["enrollment_state"]) != "active" {
				t.Fatalf("胜出学生展示异常: %v", st)
			}
		} else {
			if row.State != "pending" || row.Action != "apply" || row.Version != a.ver || row.EndedAt != nil || e.p0bRecords(id, a.uid) != 0 {
				t.Fatalf("失败学生应保持待审且无记录: %+v", row)
			}
			st := findActivity(t, e.state(a.tok), id)
			if st["joined"] != false || num(st["count"]) != 1 || str(st["enrollment_state"]) != "pending" {
				t.Fatalf("失败学生展示异常: %v", st)
			}
		}
	}
	if n := e.p0bAuditCount(id, "enrollment_review"); n != 1 {
		t.Fatalf("仅胜出审批应写审计，实际 %d", n)
	}

	// 满员后新申请被拒（FULL），不产生新行；待审队列保留。
	e.fail(http.MethodPut, "/activities/"+id+"/enrollment", e.login("s03"), map[string]any{"active": true}, 409, "FULL")
	if n := p0bCount(e, `SELECT count(*) FROM enrollments WHERE activity_id=$1 AND student_id='U-S03'`, id); n != 0 {
		t.Fatal("满员被拒不应留下申请行")
	}
	q := e.ok(http.MethodGet, "/activities/"+id+"/applications", B, nil)
	items := p0bItems(t, q)
	if len(items) != 2 || num(q["pending_count"]) != 2 || num(q["count"]) != 1 || num(q["capacity"]) != 1 {
		t.Fatalf("满员后应保留 2 条待审供明确处理: %v", q)
	}
	// 明确拒绝剩余 2 条：不建记录、释放待审数；保留 1 条正式记录。
	for _, it := range items {
		rr := p0bReview(e, id, str(it["id"]), C, false, num(it["version"]))
		if str(rr["enrollment_state"]) != "rejected" || num(rr["version"]) != num(it["version"])+1 {
			t.Fatalf("拒绝剩余申请失败: %v", rr)
		}
	}
	a := findActivity(t, e.state(f.admin), id)
	if num(a["pending_count"]) != 0 || num(a["count"]) != 1 || p0bCount(e, `SELECT count(*) FROM records WHERE activity_id=$1`, id) != 1 || p0bCount(e, `SELECT count(*) FROM enrollments WHERE activity_id=$1 AND state='rejected'`, id) != 2 {
		t.Fatalf("明确处理待审后计数异常: %v", a)
	}
	if n := e.p0bAuditCount(id, "enrollment_review"); n != 3 {
		t.Fatalf("1 通过 + 2 拒绝应共 3 条审核审计，实际 %d", n)
	}
}

// ---- T20：重叠/相邻时段冲突；同人并发审批两场重叠活动最多一场成功；相邻时段允许 ----

func TestP0BOverlapAndAdjacentConflicts(t *testing.T) {
	e := newTestEnv(t)
	s01, s02 := e.login("s01"), e.login("s02")
	s04, s06, stu2, s03 := e.login("s04"), e.login("s06"), e.login("stu2"), e.login("s03")

	// 第一天：甲 10–12（s01 带队）、乙 11–13（s02 带队）、丙 12–13（s01 带队，与甲首尾相接）。
	x, _, _ := e.p0bNewAct("重叠甲", 5, []string{"s01"}, 1, 10, 0, 12, 0)
	y, _, _ := e.p0bNewAct("重叠乙", 5, []string{"s02"}, 1, 11, 0, 13, 0)
	z, _, _ := e.p0bNewAct("相邻丙", 5, []string{"s01"}, 1, 12, 0, 13, 0)

	// 依次审批：先通过甲，再通过重叠乙应 TIME_CONFLICT（不产生记录）；相邻丙允许。
	rx := p0bApply(e, x, s06)
	if str(rx["enrollment_state"]) != "pending" {
		t.Fatalf("s06 申请甲异常: %v", rx)
	}
	ry := p0bApply(e, y, s06)
	if str(ry["enrollment_state"]) != "pending" {
		t.Fatalf("s06 申请乙异常: %v", ry)
	}
	ax := p0bReview(e, x, str(rx["id"]), s01, true, num(rx["version"]))
	if str(ax["enrollment_state"]) != "active" || num(ax["count"]) != 1 || e.p0bRecords(x, "U-S06") != 1 {
		t.Fatalf("通过甲失败: %v", ax)
	}
	er := e.fail(http.MethodPost, "/activities/"+y+"/applications/"+str(ry["id"]), s02, map[string]any{"approve": true, "version": num(ry["version"])}, 409, "TIME_CONFLICT")
	conf, _ := er["conflict"].(map[string]any)
	if str(conf["activity_id"]) != x || str(conf["title"]) != "重叠甲" || str(conf["overlap_start"]) == "" || str(conf["overlap_end"]) == "" || !strings.Contains(str(er["message"]), "重叠甲") {
		t.Fatalf("重叠冲突应指明冲突活动与重叠时段: %v", er)
	}
	if row := e.p0bEnroll(y, "U-S06"); row.State != "pending" || row.Version != num(ry["version"]) || e.p0bRecords(y, "U-S06") != 0 {
		t.Fatalf("冲突失败后乙应保持待审且无记录: %+v", row)
	}
	// 相邻时段允许：s06 已通过甲（10–12），申请并通过丙（12–13）。
	rz := p0bApply(e, z, s06)
	if str(rz["enrollment_state"]) != "pending" || num(rz["count"]) != 0 {
		t.Fatalf("相邻时段申请应允许: %v", rz)
	}
	az := p0bReview(e, z, str(rz["id"]), s01, true, num(rz["version"]))
	if str(az["enrollment_state"]) != "active" || num(az["count"]) != 1 || e.p0bRecords(z, "U-S06") != 1 {
		t.Fatalf("相邻时段通过应允许: %v", az)
	}
	if n := p0bCount(e, `SELECT count(*) FROM enrollments WHERE activity_id IN ($1,$2,$3) AND student_id='U-S06' AND state='active'`, x, y, z); n != 2 {
		t.Fatalf("s06 应恰好有甲、丙 2 个 active 报名，实际 %d", n)
	}
	if n := p0bCount(e, `SELECT count(*) FROM records WHERE activity_id IN ($1,$2,$3) AND student_id='U-S06'`, x, y, z); n != 2 {
		t.Fatalf("s06 应恰好有 2 条正式记录（乙无记录），实际 %d", n)
	}

	// 第二天：同人同时审批两场重叠活动（并发），最多一场成功；失败方 TIME_CONFLICT 且无记录。
	xc, _, _ := e.p0bNewAct("并发重叠甲", 5, []string{"stu2"}, 2, 10, 0, 12, 0)
	yc, _, _ := e.p0bNewAct("并发重叠乙", 5, []string{"s03"}, 2, 11, 0, 13, 0)
	px := p0bApply(e, xc, s04)
	py := p0bApply(e, yc, s04)
	if str(px["enrollment_state"]) != "pending" || str(py["enrollment_state"]) != "pending" {
		t.Fatalf("断开重叠活动均可在待审阶段提交: %v / %v", px, py)
	}
	res := p0bParallel(
		func() p0bRes {
			return e.p0bSend(http.MethodPost, "/activities/"+xc+"/applications/"+str(px["id"]), stu2, map[string]any{"approve": true, "version": num(px["version"])})
		},
		func() p0bRes {
			return e.p0bSend(http.MethodPost, "/activities/"+yc+"/applications/"+str(py["id"]), s03, map[string]any{"approve": true, "version": num(py["version"])})
		},
	)
	win, conflict := -1, -1
	for i, r := range res {
		if r.Err != nil {
			t.Fatalf("跨活动并发审批 %d 失败: %v", i, r.Err)
		}
		switch r.Status {
		case 200:
			if win >= 0 {
				t.Fatalf("同一学生重叠活动并发通过最多成功一场: %v", res)
			}
			if str(r.Body["enrollment_state"]) != "active" || num(r.Body["count"]) != 1 || str(r.Body["record_id"]) == "" {
				t.Fatalf("胜出回执异常: %v", r.Body)
			}
			win = i
		case 409:
			if str(r.Body["code"]) != "TIME_CONFLICT" || conflict >= 0 {
				t.Fatalf("失败端应为 TIME_CONFLICT: %v", r.Body)
			}
			conflict = i
		default:
			t.Fatalf("跨活动并发审批出现非预期响应: %d %s", r.Status, string(r.Raw))
		}
	}
	if win < 0 || conflict < 0 || win == conflict {
		t.Fatalf("同人重叠活动并发通过应恰好 1 成功 1 冲突，实际 win=%d conflict=%d", win, conflict)
	}
	winAct, winEID, loseAct, loseEID, loseVer := xc, str(px["id"]), yc, str(py["id"]), num(py["version"])
	winRowStudent, loseRowStudent := "U-S04", "U-S04"
	if win == 1 {
		winAct, winEID, loseAct, loseEID, loseVer = yc, str(py["id"]), xc, str(px["id"]), num(px["version"])
	}
	conf2, _ := res[conflict].Body["conflict"].(map[string]any)
	if str(conf2["activity_id"]) != winAct {
		t.Fatalf("冲突对象应指向已通过的活动 %s，实际 %v", winAct, res[conflict].Body)
	}
	if row := e.p0bEnroll(winAct, winRowStudent); row.ID != winEID || row.State != "active" || row.Version != 2 || e.p0bRecords(winAct, winRowStudent) != 1 {
		t.Fatalf("胜出活动行/记录异常: %+v", row)
	}
	if row := e.p0bEnroll(loseAct, loseRowStudent); row.ID != loseEID || row.State != "pending" || row.Version != loseVer || e.p0bRecords(loseAct, loseRowStudent) != 0 {
		t.Fatalf("冲突活动应保持待审且无记录: %+v", row)
	}
	if n := p0bCount(e, `SELECT count(*) FROM records WHERE activity_id IN ($1,$2) AND student_id='U-S04'`, xc, yc); n != 1 {
		t.Fatalf("跨活动并发后应恰好 1 条记录，实际 %d", n)
	}
	if n := p0bCount(e, `SELECT count(*) FROM enrollments WHERE activity_id IN ($1,$2) AND student_id='U-S04' AND state='active'`, xc, yc); n != 1 {
		t.Fatalf("跨活动并发后应恰好 1 个 active，实际 %d", n)
	}
}

// ---- T21：撤回与通过并发、旧版/迟到的撤回消息不得取消已通过报名 ----

func TestP0BWithdrawApproveRaceAndLateWithdraw(t *testing.T) {
	f := p0bSetup(t, "撤回与通过并发", 5)
	e, id := f.e, f.actID
	B, A, D := f.leaderB, f.applicant, f.other

	// 场景 1：A 申请 v1；B 通过 与 A 撤回（expected_state=pending, version=1）并发。
	ar := p0bApply(e, id, A)
	eidA, vA := str(ar["id"]), num(ar["version"])
	res := p0bParallel(
		func() p0bRes {
			return e.p0bSend(http.MethodPost, "/activities/"+id+"/applications/"+eidA, B, map[string]any{"approve": true, "version": vA})
		},
		func() p0bRes {
			return e.p0bSend(http.MethodPut, "/activities/"+id+"/enrollment", A, map[string]any{"active": false, "expected_state": "pending", "version": vA})
		},
	)
	for i, r := range res {
		if r.Err != nil {
			t.Fatalf("并发请求 %d 失败: %v", i, r.Err)
		}
	}
	row := e.p0bEnroll(id, "U-S04")
	st := findActivity(t, e.state(A), id)
	aStillActive := false
	if res[0].Status == 200 { // 通过先提交：最终必须保持 active，撤回不得静默取消
		aStillActive = true
		if res[1].Status != 409 || str(res[1].Body["code"]) != "STATE_CHANGED" {
			t.Fatalf("通过胜出时撤回应返回 409 STATE_CHANGED，实际 %d %v", res[1].Status, res[1].Body)
		}
		if row.State != "active" || row.Action != "approve" || row.Version != vA+1 || e.p0bRecords(id, "U-S04") != 1 {
			t.Fatalf("通过胜出后状态/记录异常: %+v", row)
		}
		if st["joined"] != true || str(st["enrollment_state"]) != "active" || str(st["enrollment_action"]) != "approve" || num(st["enrollment_version"]) != vA+1 || num(st["count"]) != 1 {
			t.Fatalf("通过胜出后学生展示异常: %v", st)
		}
		if e.p0bAuditCount(id, "enrollment_review") != 1 || e.p0bAuditCount(id, "enrollment_withdraw") != 0 {
			t.Fatalf("通过胜出时审计异常: review=%d withdraw=%d", e.p0bAuditCount(id, "enrollment_review"), e.p0bAuditCount(id, "enrollment_withdraw"))
		}
		// 迟到撤回（旧版本/旧状态）重放：不得取消已通过报名。
		e.fail(http.MethodPut, "/activities/"+id+"/enrollment", A, map[string]any{"active": false, "expected_state": "pending", "version": vA}, 409, "STATE_CHANGED")
		e.fail(http.MethodPut, "/activities/"+id+"/enrollment", A, map[string]any{"active": false, "version": vA}, 409, "STALE_VERSION")
		if row = e.p0bEnroll(id, "U-S04"); row.State != "active" || row.Version != vA+1 || e.p0bRecords(id, "U-S04") != 1 || e.p0bAuditCount(id, "enrollment_withdraw") != 0 {
			t.Fatalf("迟到撤回不得改变已通过报名: %+v", row)
		}
	} else if res[1].Status == 200 { // 撤回先提交：通过失败 STALE_VERSION，最终 left/withdraw 且无记录
		if res[0].Status != 409 || str(res[0].Body["code"]) != "STALE_VERSION" {
			t.Fatalf("撤回胜出时通过应返回 409 STALE_VERSION，实际 %d %v", res[0].Status, res[0].Body)
		}
		if str(res[1].Body["enrollment_state"]) != "left" || str(res[1].Body["enrollment_action"]) != "withdraw" || num(res[1].Body["version"]) != vA+1 || res[1].Body["joined"] != false || num(res[1].Body["count"]) != 0 {
			t.Fatalf("撤回胜出回执异常: %v", res[1].Body)
		}
		if row.State != "left" || row.Action != "withdraw" || row.Version != vA+1 || row.EndedAt == nil || e.p0bRecords(id, "U-S04") != 0 {
			t.Fatalf("撤回胜出后行/记录异常: %+v", row)
		}
		if st["joined"] != false || str(st["enrollment_state"]) != "left" || str(st["enrollment_action"]) != "withdraw" || num(st["enrollment_version"]) != vA+1 || num(st["count"]) != 0 {
			t.Fatalf("撤回胜出后学生展示异常: %v", st)
		}
		if e.p0bAuditCount(id, "enrollment_review") != 0 || e.p0bAuditCount(id, "enrollment_withdraw") != 1 {
			t.Fatalf("撤回胜出时审计异常: review=%d withdraw=%d", e.p0bAuditCount(id, "enrollment_review"), e.p0bAuditCount(id, "enrollment_withdraw"))
		}
		e.fail(http.MethodPost, "/activities/"+id+"/applications/"+eidA, B, map[string]any{"approve": true, "version": vA}, 409, "STALE_VERSION")
		if row = e.p0bEnroll(id, "U-S04"); row.State != "left" || e.p0bRecords(id, "U-S04") != 0 {
			t.Fatalf("撤回后旧通过请求不得成功: %+v", row)
		}
	} else {
		t.Fatalf("撤回/通过并发结果非预期: approve=%d %s withdraw=%d %s", res[0].Status, string(res[0].Raw), res[1].Status, string(res[1].Raw))
	}

	// 场景 2：D 已通过后收到按“待审撤回”构造的迟到消息，一律冲突，不取消名额。
	dr := p0bApply(e, id, D)
	eidD, vD := str(dr["id"]), num(dr["version"])
	ad := p0bReview(e, id, eidD, B, true, vD)
	if str(ad["enrollment_state"]) != "active" || num(ad["version"]) != vD+1 || str(ad["record_id"]) == "" {
		t.Fatalf("D 通过异常: %v", ad)
	}
	beforeReview := e.p0bAuditCount(id, "enrollment_review")
	beforeWithdraw := e.p0bAuditCount(id, "enrollment_withdraw")
	e.fail(http.MethodPut, "/activities/"+id+"/enrollment", D, map[string]any{"active": false, "expected_state": "pending", "version": vD}, 409, "STATE_CHANGED")
	e.fail(http.MethodPut, "/activities/"+id+"/enrollment", D, map[string]any{"active": false, "expected_state": "pending"}, 409, "STATE_CHANGED")
	e.fail(http.MethodPut, "/activities/"+id+"/enrollment", D, map[string]any{"active": false, "version": vD}, 409, "STALE_VERSION")
	rowD := e.p0bEnroll(id, "U-S05")
	if rowD.State != "active" || rowD.Action != "approve" || rowD.Version != vD+1 || rowD.EndedAt != nil || e.p0bRecords(id, "U-S05") != 1 {
		t.Fatalf("已通过后迟到撤回不得影响状态: %+v", rowD)
	}
	if e.p0bAuditCount(id, "enrollment_review") != beforeReview || e.p0bAuditCount(id, "enrollment_withdraw") != beforeWithdraw {
		t.Fatal("失败的撤回请求不应写审计")
	}
	stD := findActivity(t, e.state(D), id)
	wantCount := 1
	if aStillActive {
		wantCount = 2
	}
	if stD["joined"] != true || str(stD["enrollment_state"]) != "active" || num(stD["enrollment_version"]) != vD+1 || num(stD["count"]) != wantCount {
		t.Fatalf("D 展示应为已报名且人数为 %d: %v", wantCount, stD)
	}
}

// ---- T22：报名截止后开场前可审核；带待审开场需 confirm_pending；开场后剩余申请失效且不能再审核 ----

func TestP0BDeadlineReviewAndOpenWithPending(t *testing.T) {
	e := newTestEnv(t)
	admin, s01, s02 := e.login("admin"), e.login("s01"), e.login("s02")
	s04, s05, s06, s03 := e.login("s04"), e.login("s05"), e.login("s06"), e.login("s03")
	id, av, _ := e.p0bNewAct("截止后审核与带待审开场", 5, []string{"s01", "s02"}, 1, 10, 0, 12, 0)

	// 三名学生在报名期内提交申请（截止前均已 pending）。
	ra := p0bApply(e, id, s04)
	rd := p0bApply(e, id, s05)
	re := p0bApply(e, id, s06)
	eidA, vA := str(ra["id"]), num(ra["version"])
	eidD, vD := str(rd["id"]), num(rd["version"])
	eidE, vE := str(re["id"]), num(re["version"])
	if vA != 1 || vD != 1 || vE != 1 {
		t.Fatalf("初始申请版本应为 1: %d/%d/%d", vA, vD, vE)
	}

	// 把活动推进到“已过报名截止、尚未到开始时间”：审核仍应允许（published 且 now < EndAt）。
	now := e.now().Truncate(time.Second)
	deadline := now.Add(-1 * time.Minute)
	e.exec(`UPDATE activities SET deadline=$2 WHERE id=$1`, id, deadline)

	// 截止后、开场前：通过 A、拒绝 D 均可办理。
	aa := p0bReview(e, id, eidA, s01, true, vA)
	if str(aa["enrollment_state"]) != "active" || num(aa["pending_count"]) != 2 || num(aa["count"]) != 1 || str(aa["record_id"]) == "" {
		t.Fatalf("截止后开场前通过应允许: %v", aa)
	}
	dd := p0bReview(e, id, eidD, s02, false, vD)
	if str(dd["enrollment_state"]) != "rejected" || num(dd["pending_count"]) != 1 || num(dd["count"]) != 1 {
		t.Fatalf("截止后开场前拒绝应允许: %v", dd)
	}
	q := e.ok(http.MethodGet, "/activities/"+id+"/applications", s01, nil)
	if items := p0bItems(t, q); len(items) != 1 || str(items[0]["id"]) != eidE || num(q["pending_count"]) != 1 || num(q["count"]) != 1 {
		t.Fatalf("截止后队列应只剩 E: %v", q)
	}
	if e.p0bRecords(id, "U-S04") != 1 || e.p0bRecords(id, "U-S05") != 0 || e.p0bRecords(id, "U-S06") != 0 {
		t.Fatal("截止后审核后的记录数异常")
	}

	// 进入可开场时间窗（开始前 15 分钟内且未到结束时间），此时仍有 1 份待审申请。
	start := now.Add(5 * time.Minute)
	end := now.Add(30 * time.Minute)
	e.exec(`UPDATE activities SET start_at=$2,end_at=$3 WHERE id=$1`, id, start, end)

	// 带 1 份待审开场：无 confirm_pending 必须被拦截，不能改动活动/申请/停码。
	er := e.fail(http.MethodPost, "/activities/"+id+"/actions", admin, map[string]any{"action": "open", "version": av}, 409, "PENDING_APPLICATIONS")
	if num(er["pending_count"]) != 1 || er["confirm_pending_required"] != true || !strings.Contains(str(er["message"]), "待审") {
		t.Fatalf("带待审开场拦截提示不完整: %v", er)
	}
	cur := findActivity(t, e.state(admin), id)
	if str(cur["status"]) != "published" || num(cur["version"]) != av || num(cur["pending_count"]) != 1 || cur["joined"] != false {
		t.Fatalf("被拦截开场不应改变活动状态/版本: %v", cur)
	}
	if row := e.p0bEnroll(id, "U-S06"); row.State != "pending" || row.Version != vE {
		t.Fatalf("被拦截开场不应处理待审申请: %+v", row)
	}
	if n := p0bCount(e, `SELECT count(*) FROM code_rounds WHERE activity_id=$1`, id); n != 0 {
		t.Fatalf("被拦截开场不应生成现场码轮次，实际 %d", n)
	}

	// 显式 confirm_pending:true 后开场成功：剩余待审 E 转为 expired/expire，不建记录、不记缺勤。
	op := e.ok(http.MethodPost, "/activities/"+id+"/actions", admin, map[string]any{"action": "open", "version": av, "confirm_pending": true})
	if str(op["status"]) != "in" || num(op["version"]) != av+1 || num(op["pending_expired"]) != 1 {
		t.Fatalf("确认带待审开场回执异常: %v", op)
	}
	actObj, _ := op["activity"].(map[string]any)
	if str(actObj["status"]) != "in" || num(actObj["pending_count"]) != 0 || num(actObj["count"]) != 1 {
		t.Fatalf("确认开场后活动摘要异常: %v", actObj)
	}
	rowE := e.p0bEnroll(id, "U-S06")
	if rowE.State != "expired" || rowE.Action != "expire" || rowE.Version != vE+1 || rowE.EndedAt == nil || e.p0bRecords(id, "U-S06") != 0 {
		t.Fatalf("开场后剩余待审应失效且无记录: %+v", rowE)
	}
	if row := e.p0bEnroll(id, "U-S04"); row.State != "active" || row.Version != 2 || e.p0bRecords(id, "U-S04") != 1 {
		t.Fatalf("开场不应影响已通过学生: %+v", row)
	}
	if row := e.p0bEnroll(id, "U-S05"); row.State != "rejected" || row.Version != 2 {
		t.Fatalf("开场不应影响已拒绝学生: %+v", row)
	}
	if n := p0bCount(e, `SELECT count(*) FROM attendance_events WHERE activity_id=$1`, id); n != 0 {
		t.Fatalf("失效待审不应产生考勤/缺勤事件，实际 %d", n)
	}
	opens := e.p0bAudits(id, "activity_open")
	if len(opens) != 1 || num(opens[0].Detail["pending_expired"]) != 1 || opens[0].Detail["confirmed_pending"] != true {
		t.Fatalf("开场审计应记录确认与失效数量: %+v", opens)
	}

	// 开场后停止审核与查看：applications 409；对 E/A 的通过/拒绝一律失败且无变化。
	e.fail(http.MethodGet, "/activities/"+id+"/applications", s01, nil, 409, "PHASE_CHANGED")
	e.fail(http.MethodGet, "/activities/"+id+"/applications", admin, nil, 409, "PHASE_CHANGED")
	e.fail(http.MethodPost, "/activities/"+id+"/applications/"+eidE, s01, map[string]any{"approve": true, "version": vE}, 409, "STALE_VERSION")
	e.fail(http.MethodPost, "/activities/"+id+"/applications/"+eidE, s02, map[string]any{"approve": false, "version": vE}, 409, "STALE_VERSION")
	e.fail(http.MethodPost, "/activities/"+id+"/applications/"+eidA, s01, map[string]any{"approve": true, "version": vA + 1}, 409, "STALE_VERSION")
	if row := e.p0bEnroll(id, "U-S06"); row.State != "expired" || row.Version != vE+1 || e.p0bRecords(id, "U-S06") != 0 {
		t.Fatalf("开场后审核尝试不得改变已失效申请: %+v", row)
	}
	if e.p0bRecords(id, "U-S04") != 1 || e.p0bAuditCount(id, "enrollment_review") != 2 {
		t.Fatalf("开场后审核尝试不得新增记录/审计: rec=%d audit=%d", e.p0bRecords(id, "U-S04"), e.p0bAuditCount(id, "enrollment_review"))
	}
	// 新申请也停止（PHASE_CHANGED）。
	e.fail(http.MethodPut, "/activities/"+id+"/enrollment", s03, map[string]any{"active": true}, 409, "PHASE_CHANGED")
	if n := p0bCount(e, `SELECT count(*) FROM enrollments WHERE activity_id=$1 AND student_id='U-S03'`, id); n != 0 {
		t.Fatal("开场后新申请不应留下报名行")
	}
	stE := findActivity(t, e.state(s06), id)
	if stE["joined"] != false || str(stE["enrollment_state"]) != "expired" || str(stE["enrollment_action"]) != "expire" || num(stE["enrollment_version"]) != vE+1 || num(stE["count"]) != 1 || len(recordsOf(e.state(s06), id)) != 0 {
		t.Fatalf("开场后失效学生展示异常: %v", stE)
	}
	// 导出仅 1 条正式记录（A）。
	rep := e.ok(http.MethodGet, "/reports/activities?activity_id="+id+"&format=json", admin, nil)
	if num(rep["total"]) != 1 {
		t.Fatalf("开场后导出应仅含正式记录 A: %v", rep["total"])
	}

	// 无待审申请时，学生带队人可直接开场（无需 confirm_pending）。
	id2, _, _ := e.p0bNewAct("无待审直接开场", 3, []string{"s01"}, 1, 13, 0, 15, 0)
	now2 := e.now().Truncate(time.Second)
	e.exec(`UPDATE activities SET start_at=$2,end_at=$3 WHERE id=$1`, id2, now2.Add(-2*time.Minute), now2.Add(20*time.Minute))
	op2 := e.ok(http.MethodPost, "/activities/"+id2+"/actions", s01, map[string]any{"action": "open", "version": 1})
	if str(op2["status"]) != "in" || num(op2["version"]) != 2 || num(op2["pending_expired"]) != 0 {
		t.Fatalf("无待审时学生带队人应可直接开场: %v", op2)
	}
}

// ---- T23：撤销、未开场关闭、提前结场与到期未开场收尾：待审无缺勤/记录，名额与统计准确 ----

func TestP0BCancelCloseAndDueExpiry(t *testing.T) {
	e := newTestEnv(t)
	admin, s01, s02 := e.login("admin"), e.login("s01"), e.login("s02")
	s04, s05, s06, s03 := e.login("s04"), e.login("s05"), e.login("s06"), e.login("s03")

	// ---- A：撤销（published、未到开始时间）----
	actA, _, _ := e.p0bNewAct("撤销场次", 5, []string{"s01", "s02"}, 1, 10, 0, 12, 0)
	ra := p0bApply(e, actA, s04)
	apA := p0bReview(e, actA, str(ra["id"]), s01, true, num(ra["version"]))
	if str(apA["enrollment_state"]) != "active" || e.p0bRecords(actA, "U-S04") != 1 {
		t.Fatalf("撤销前准备通过 A 失败: %v", apA)
	}
	rd := p0bApply(e, actA, s05) // D 待审 v1
	if str(rd["enrollment_state"]) != "pending" {
		t.Fatalf("撤销前准备 D 待审失败: %v", rd)
	}
	cp := e.ok(http.MethodPost, "/activities/"+actA+"/actions", admin, map[string]any{"action": "cancel", "reason": "场地临时维修", "version": 1})
	if str(cp["status"]) != "cancelled" || num(cp["version"]) != 2 {
		t.Fatalf("撤销回执异常: %v", cp)
	}
	rowA := e.p0bEnroll(actA, "U-S04")
	rowD := e.p0bEnroll(actA, "U-S05")
	if rowA.State != "cancelled" || rowA.Action != "release" || rowA.Version != 3 || rowA.EndedAt == nil {
		t.Fatalf("撤销后正式报名行应为 cancelled/release/v3: %+v", rowA)
	}
	if rowD.State != "cancelled" || rowD.Action != "release" || rowD.Version != 2 || rowD.EndedAt == nil {
		t.Fatalf("撤销后待审行应为 cancelled/release/v2: %+v", rowD)
	}
	if p0bCount(e, `SELECT count(*) FROM records WHERE activity_id=$1`, actA) != 0 || p0bCount(e, `SELECT count(*) FROM attendance_events WHERE activity_id=$1`, actA) != 0 {
		t.Fatal("撤销后不得保留任何记录/考勤/缺勤")
	}
	stA := findActivity(t, e.state(s04), actA)
	if stA["joined"] != false || str(stA["enrollment_state"]) != "cancelled" || str(stA["enrollment_action"]) != "release" || num(stA["enrollment_version"]) != 3 || num(stA["count"]) != 0 || len(recordsOf(e.state(s04), actA)) != 0 {
		t.Fatalf("撤销后申请人活动状态异常: %v", stA)
	}
	stD := findActivity(t, e.state(s05), actA)
	if stD["joined"] != false || str(stD["enrollment_state"]) != "cancelled" || str(stD["enrollment_action"]) != "release" || num(stD["enrollment_version"]) != 2 || num(stD["count"]) != 0 {
		t.Fatalf("撤销后待审学生活动状态异常: %v", stD)
	}
	e.fail(http.MethodGet, "/activities/"+actA+"/applications", s01, nil, 409, "PHASE_CHANGED")
	e.fail(http.MethodPost, "/activities/"+actA+"/applications/"+str(rd["id"]), s01, map[string]any{"approve": true, "version": 1}, 409, "STALE_VERSION")
	e.fail(http.MethodPost, "/activities/"+actA+"/applications/"+str(ra["id"]), s02, map[string]any{"approve": false, "version": 2}, 409, "STALE_VERSION")
	if p0bCount(e, `SELECT count(*) FROM records WHERE activity_id=$1`, actA) != 0 || e.p0bAuditCount(actA, "enrollment_review") != 1 {
		t.Fatal("撤销后审核尝试不得创建记录或审计")
	}
	if e.p0bAuditCount(actA, "activity_cancel") != 1 {
		t.Fatal("撤销应写 activity_cancel 审计")
	}
	if rep := e.ok(http.MethodGet, "/reports/activities?activity_id="+actA+"&format=json", admin, nil); num(rep["total"]) != 0 {
		t.Fatalf("撤销后导出不应含该场人次: %v", rep)
	}

	// ---- B：未开场关闭（已过开始时间、published）----
	actB, _, _ := e.p0bNewAct("未开展关闭场次", 5, []string{"s01", "s02"}, 1, 10, 0, 12, 0)
	rb := p0bApply(e, actB, s05)
	nowB := e.now().Truncate(time.Second)
	e.exec(`UPDATE activities SET start_at=$2,end_at=$3,deadline=$4 WHERE id=$1`, actB, nowB.Add(-2*time.Minute), nowB.Add(30*time.Minute), nowB.Add(-5*time.Minute))
	cl := e.ok(http.MethodPost, "/activities/"+actB+"/actions", admin, map[string]any{"action": "close", "reason": "带队人临时出差，场次未开展", "version": 1})
	if str(cl["status"]) != "closed" || num(cl["version"]) != 2 {
		t.Fatalf("未开场关闭回执异常: %v", cl)
	}
	rowB := e.p0bEnroll(actB, "U-S05")
	if rowB.State != "cancelled" || rowB.Action != "release" || rowB.Version != num(rb["version"])+1 || rowB.EndedAt == nil {
		t.Fatalf("未开场关闭后待审行应为 cancelled/release: %+v", rowB)
	}
	if p0bCount(e, `SELECT count(*) FROM records WHERE activity_id=$1`, actB) != 0 || p0bCount(e, `SELECT count(*) FROM attendance_events WHERE activity_id=$1`, actB) != 0 {
		t.Fatal("未开场关闭不得产生记录/缺勤")
	}
	e.fail(http.MethodGet, "/activities/"+actB+"/applications", s01, nil, 409, "PHASE_CHANGED")
	e.fail(http.MethodPost, "/activities/"+actB+"/applications/"+str(rb["id"]), s01, map[string]any{"approve": true, "version": num(rb["version"])}, 409, "STALE_VERSION")
	stB := findActivity(t, e.state(s05), actB)
	if stB["joined"] != false || str(stB["enrollment_state"]) != "cancelled" || str(stB["enrollment_action"]) != "release" || num(stB["count"]) != 0 {
		t.Fatalf("未开场关闭后学生展示异常: %v", stB)
	}
	if e.p0bAuditCount(actB, "activity_close_unstarted") != 1 {
		t.Fatal("未开场关闭应写 activity_close_unstarted 审计")
	}

	// ---- C：提前结场（in 阶段）；若仍有待审（异常/旧数据）同步 cancelled/release，不建记录、不记缺勤 ----
	actC, _, _ := e.p0bNewAct("提前结场场次", 5, []string{"s01", "s02"}, 1, 10, 0, 12, 0)
	rcA := p0bApply(e, actC, s04)
	rcAp := p0bReview(e, actC, str(rcA["id"]), s01, true, num(rcA["version"]))
	if str(rcAp["enrollment_state"]) != "active" || e.p0bRecords(actC, "U-S04") != 1 {
		t.Fatalf("提前结场准备 active 失败: %v", rcAp)
	}
	rcD := p0bApply(e, actC, s05) // 待审（模拟开场后仍有待审的异常数据）
	nowC := e.now().Truncate(time.Second)
	e.exec(`UPDATE activities SET status='in', opened_at=$2, start_at=$3, end_at=$4 WHERE id=$1`, actC, nowC.Add(-2*time.Minute), nowC.Add(-2*time.Minute), nowC.Add(30*time.Minute))
	clC := e.ok(http.MethodPost, "/activities/"+actC+"/actions", admin, map[string]any{"action": "close", "reason": "现场临时暴雨提前结束", "version": 1})
	if str(clC["status"]) != "closed" || num(clC["version"]) != 2 {
		t.Fatalf("提前结场回执异常: %v", clC)
	}
	rowCD := e.p0bEnroll(actC, "U-S05")
	if rowCD.State != "cancelled" || rowCD.Action != "release" || rowCD.Version != num(rcD["version"])+1 || rowCD.EndedAt == nil || e.p0bRecords(actC, "U-S05") != 0 {
		t.Fatalf("提前结场后待审应为 cancelled/release 且无记录: %+v", rowCD)
	}
	rowCA := e.p0bEnroll(actC, "U-S04")
	if rowCA.State != "active" || rowCA.Action != "approve" || rowCA.Version != 2 {
		t.Fatalf("提前结场不应改变 active 报名行: %+v", rowCA)
	}
	if p0bCount(e, `SELECT count(*) FROM records WHERE activity_id=$1`, actC) != 1 || p0bCount(e, `SELECT count(*) FROM attendance_events WHERE activity_id=$1`, actC) != 0 {
		t.Fatalf("提前结场应只保留正式记录，无缺勤事件: rec=%d ev=%d", p0bCount(e, `SELECT count(*) FROM records WHERE activity_id=$1`, actC), p0bCount(e, `SELECT count(*) FROM attendance_events WHERE activity_id=$1`, actC))
	}
	var recStatusC, anomalyC string
	if err := e.app.DB.QueryRow(context.Background(), `SELECT status,anomaly FROM records WHERE activity_id=$1 AND student_id='U-S04'`, actC).Scan(&recStatusC, &anomalyC); err != nil {
		t.Fatalf("读取提前结场记录失败: %v", err)
	}
	if recStatusC != "exception" || anomalyC != "缺签到和签退" {
		t.Fatalf("无考勤的正式记录结场后应为异常缺签到和签退: status=%s anomaly=%s", recStatusC, anomalyC)
	}
	stCD := findActivity(t, e.state(s05), actC)
	if stCD["joined"] != false || str(stCD["enrollment_state"]) != "cancelled" || str(stCD["enrollment_action"]) != "release" || num(stCD["count"]) != 1 || len(recordsOf(e.state(s05), actC)) != 0 {
		t.Fatalf("提前结场后待审学生展示异常: %v", stCD)
	}
	stCA := findActivity(t, e.state(s04), actC)
	if stCA["joined"] != true || str(stCA["enrollment_state"]) != "active" || num(stCA["count"]) != 1 {
		t.Fatalf("提前结场后正式学生展示异常: %v", stCA)
	}
	e.fail(http.MethodGet, "/activities/"+actC+"/applications", s01, nil, 409, "PHASE_CHANGED")
	e.fail(http.MethodPost, "/activities/"+actC+"/applications/"+str(rcD["id"]), s02, map[string]any{"approve": true, "version": num(rcD["version"])}, 409, "STALE_VERSION")
	if e.p0bAuditCount(actC, "activity_close") != 1 {
		t.Fatal("提前结场应写 activity_close 审计")
	}
	// 未拷问缺勤表：记录数 1（仅 A），待审 D 无记录。
	if e.p0bRecords(actC, "U-S05") != 0 || e.p0bRecords(actC, "U-S04") != 1 {
		t.Fatal("待审学生在提前结场后不应产生缺勤/劳动记录")
	}

	// ---- D：到达 EndAt 且仍 published 未开场 → /state 触发 finalizeDue：待审 expired/expire，无记录、不改活动状态 ----
	actD, _, _ := e.p0bNewAct("到期未开场收尾", 5, []string{"s01", "s02"}, 1, 10, 0, 12, 0)
	p0bApply(e, actD, s04)
	p0bApply(e, actD, s05)
	nowD := e.now().Truncate(time.Second)
	e.exec(`UPDATE activities SET start_at=$2,end_at=$3,deadline=$4 WHERE id=$1`, actD, nowD.Add(-20*time.Minute), nowD.Add(-1*time.Minute), nowD.Add(-30*time.Minute))
	dueA := findActivity(t, e.state(s04), actD)
	if str(dueA["status"]) != "published" || dueA["pending_close"] != true || num(dueA["count"]) != 0 || dueA["joined"] != false ||
		str(dueA["enrollment_state"]) != "expired" || str(dueA["enrollment_action"]) != "expire" || num(dueA["enrollment_version"]) != 2 {
		t.Fatalf("到期未开场后待审学生展示异常: %v", dueA)
	}
	for _, uid := range []string{"U-S04", "U-S05"} {
		row := e.p0bEnroll(actD, uid)
		if row.State != "expired" || row.Action != "expire" || row.Version != 2 || row.EndedAt == nil || e.p0bRecords(actD, uid) != 0 {
			t.Fatalf("到期未开场 %s 应为 expired/expire/v2 且无记录: %+v", uid, row)
		}
	}
	if st := e.p0bEnroll(actD, "U-S04"); st.EnrolledAt == nil {
		t.Fatal("到期收尾不应清空 enrolled_at")
	}
	if n := p0bCount(e, `SELECT count(*) FROM activities WHERE id=$1 AND status='published'`, actD); n != 1 {
		t.Fatal("到期未开场收尾不应自动改变活动状态（仍由管理员关闭）")
	}
	if p0bCount(e, `SELECT count(*) FROM records WHERE activity_id=$1`, actD) != 0 || p0bCount(e, `SELECT count(*) FROM attendance_events WHERE activity_id=$1`, actD) != 0 {
		t.Fatal("到期未开场收尾不得产生记录/缺勤")
	}
	if a := findActivity(t, e.state(admin), actD); num(a["pending_count"]) != 0 || num(a["count"]) != 0 {
		t.Fatalf("到期收尾后管理员计数异常: %v", a)
	}
	e.fail(http.MethodGet, "/activities/"+actD+"/applications", s01, nil, 409, "PHASE_CHANGED")
	e.fail(http.MethodPost, "/activities/"+actD+"/applications/"+str(e.p0bEnroll(actD, "U-S04").ID), s01, map[string]any{"approve": true, "version": 1}, 409, "STALE_VERSION")
	e.fail(http.MethodPost, "/activities/"+actD+"/applications/"+str(e.p0bEnroll(actD, "U-S05").ID), s02, map[string]any{"approve": false, "version": 1}, 409, "STALE_VERSION")
	if rep := e.ok(http.MethodGet, "/reports/activities?activity_id="+actD+"&format=json", admin, nil); num(rep["total"]) != 0 {
		t.Fatalf("到期未开场不应进入导出明细: %v", rep)
	}
	// 活动仍可正常关闭（未开展）且不产生记录。
	dueClose := e.ok(http.MethodPost, "/activities/"+actD+"/actions", admin, map[string]any{"action": "close", "reason": "超期未开展，统一关闭", "version": 1})
	if str(dueClose["status"]) != "closed" || num(dueClose["version"]) != 2 || p0bCount(e, `SELECT count(*) FROM records WHERE activity_id=$1`, actD) != 0 {
		t.Fatalf("到期后关闭未开场场次异常: %v", dueClose)
	}
	if row := e.p0bEnroll(actD, "U-S04"); row.State != "expired" || row.Action != "expire" || row.Version != 2 {
		t.Fatalf("关闭未开场场次不应改写已 expired 的待审行: %+v", row)
	}

	// ---- E：仅调用 GET /applications 被拒时，到期收尾也应由读事务落库（finalizeDue）----
	actE, _, _ := e.p0bNewAct("到期收尾GET触发", 5, []string{"s01", "s02"}, 1, 13, 0, 15, 0)
	re := p0bApply(e, actE, s06)
	nowE := e.now().Truncate(time.Second)
	e.exec(`UPDATE activities SET start_at=$2,end_at=$3,deadline=$4 WHERE id=$1`, actE, nowE.Add(-20*time.Minute), nowE.Add(-1*time.Minute), nowE.Add(-30*time.Minute))
	e.fail(http.MethodGet, "/activities/"+actE+"/applications", s01, nil, 409, "PHASE_CHANGED")
	rowE := e.p0bEnroll(actE, "U-S06")
	if rowE.ID != str(re["id"]) || rowE.State != "expired" || rowE.Action != "expire" || rowE.Version != num(re["version"])+1 || rowE.EndedAt == nil || e.p0bRecords(actE, "U-S06") != 0 {
		t.Fatalf("GET applications 被拒时也应把到期待审收尾为 expired: %+v", rowE)
	}
	e.fail(http.MethodPost, "/activities/"+actE+"/applications/"+str(re["id"]), s01, map[string]any{"approve": true, "version": num(re["version"])}, 409, "STALE_VERSION")

	// ---- F：仅调用 POST applications/:eid 被拒时，到期收尾也应由 afterError 落库 ----
	actF, _, _ := e.p0bNewAct("到期收尾审核触发", 5, []string{"s01", "s02"}, 1, 14, 0, 16, 0)
	rf := p0bApply(e, actF, s03)
	nowF := e.now().Truncate(time.Second)
	e.exec(`UPDATE activities SET start_at=$2,end_at=$3,deadline=$4 WHERE id=$1`, actF, nowF.Add(-20*time.Minute), nowF.Add(-1*time.Minute), nowF.Add(-30*time.Minute))
	e.fail(http.MethodPost, "/activities/"+actF+"/applications/"+str(rf["id"]), s01, map[string]any{"approve": true, "version": num(rf["version"])}, 409, "STALE_VERSION")
	rowF := e.p0bEnroll(actF, "U-S03")
	if rowF.ID != str(rf["id"]) || rowF.State != "expired" || rowF.Action != "expire" || rowF.Version != num(rf["version"])+1 || rowF.EndedAt == nil || e.p0bRecords(actF, "U-S03") != 0 {
		t.Fatalf("审核被拒后也应把到期待审收尾为 expired: %+v", rowF)
	}
}

// ---- T24：通过后正常取消释放名额、再申请并通过；唯一有效记录，旧记录不重复统计；截止后不能退出 ----

func TestP0BCancelAfterApproveAndReapply(t *testing.T) {
	f := p0bSetup(t, "通过后取消与重申", 1)
	e, id := f.e, f.actID
	admin, B, C, A, D := f.admin, f.leaderB, f.leaderC, f.applicant, f.other
	beforeMin := num(findStudent(t, e.state(A), "U-S04")["minutes"])

	ar := p0bApply(e, id, A)
	eid, v1 := str(ar["id"]), num(ar["version"])
	ap := p0bReview(e, id, eid, B, true, v1)
	oldRecID := str(ap["record_id"])
	if str(ap["enrollment_state"]) != "active" || num(ap["count"]) != 1 || num(ap["version"]) != 2 || oldRecID == "" {
		t.Fatalf("首次通过异常: %v", ap)
	}
	if e.p0bRecords(id, "U-S04") != 1 {
		t.Fatal("首次通过后应恰有 1 条记录")
	}
	// 名额已满：D 申请被拒 FULL，不产生行。
	e.fail(http.MethodPut, "/activities/"+id+"/enrollment", D, map[string]any{"active": true}, 409, "FULL")
	if n := p0bCount(e, `SELECT count(*) FROM enrollments WHERE activity_id=$1 AND student_id='U-S05'`, id); n != 0 {
		t.Fatal("满员被拒不应留下 D 的报名行")
	}

	// 通过后正常取消：新版带 expected_state=active、version=2 → left/cancel/v3；释放名额、删除记录。
	cc := e.ok(http.MethodPut, "/activities/"+id+"/enrollment", A, map[string]any{"active": false, "expected_state": "active", "version": 2})
	if cc["ok"] != true || str(cc["enrollment_state"]) != "left" || str(cc["enrollment_action"]) != "cancel" || num(cc["version"]) != 3 || num(cc["count"]) != 0 || cc["joined"] != false || cc["already"] != false || str(cc["id"]) != eid {
		t.Fatalf("通过后取消回执异常: %v", cc)
	}
	row := e.p0bEnroll(id, "U-S04")
	if row.State != "left" || row.Action != "cancel" || row.Version != 3 || row.EndedAt == nil || e.p0bRecords(id, "U-S04") != 0 {
		t.Fatalf("取消后行/记录异常: %+v", row)
	}
	if n := p0bCount(e, `SELECT count(*) FROM records WHERE id=$1`, oldRecID); n != 0 {
		t.Fatal("取消后旧劳动记录应被删除，不得保留")
	}
	if n := p0bCount(e, `SELECT count(*) FROM record_history WHERE record_id=$1`, oldRecID); n != 0 {
		t.Fatal("取消后旧记录历史应随记录删除")
	}
	if e.p0bAuditCount(id, "enrollment_leave") != 1 {
		t.Fatal("取消报名应写 enrollment_leave 审计")
	}
	st := findActivity(t, e.state(A), id)
	if st["joined"] != false || str(st["enrollment_state"]) != "left" || str(st["enrollment_action"]) != "cancel" || num(st["enrollment_version"]) != 3 || num(st["count"]) != 0 || len(recordsOf(e.state(A), id)) != 0 {
		t.Fatalf("取消后学生展示异常: %v", st)
	}
	if a := findActivity(t, e.state(admin), id); num(a["count"]) != 0 || num(a["pending_count"]) != 0 {
		t.Fatalf("取消后管理员计数应清零: %v", a)
	}

	// 取消后重申：版本 4 pending/apply；同时 D 也可申请待审（待审不占名额）。
	re := p0bApply(e, id, A)
	if str(re["id"]) != eid || num(re["version"]) != 4 || str(re["enrollment_state"]) != "pending" || str(re["enrollment_action"]) != "apply" || num(re["count"]) != 0 || re["already"] != false {
		t.Fatalf("取消后重申回执异常: %v", re)
	}
	dr := p0bApply(e, id, D)
	if str(dr["enrollment_state"]) != "pending" || num(dr["version"]) != 1 || num(dr["count"]) != 0 {
		t.Fatalf("D 在名额释放后应可申请待审: %v", dr)
	}
	// 再次通过 A（v4 → v5）：生成新的唯一有效记录，旧记录不复活、不重复统计。
	ap2 := p0bReview(e, id, eid, B, true, 4)
	newRecID := str(ap2["record_id"])
	if str(ap2["enrollment_state"]) != "active" || num(ap2["version"]) != 5 || num(ap2["count"]) != 1 || num(ap2["pending_count"]) != 1 || newRecID == "" || newRecID == oldRecID {
		t.Fatalf("再次通过回执异常: %v (old=%s)", ap2, oldRecID)
	}
	row = e.p0bEnroll(id, "U-S04")
	if row.State != "active" || row.Action != "approve" || row.Version != 5 || row.EndedAt != nil || e.p0bRecords(id, "U-S04") != 1 {
		t.Fatalf("再次通过后行/记录异常: %+v", row)
	}
	if p0bCount(e, `SELECT count(*) FROM records WHERE id=$1`, oldRecID) != 0 || p0bCount(e, `SELECT count(*) FROM records WHERE id=$1`, newRecID) != 1 {
		t.Fatal("只应存在新记录，旧记录不得复活或重复统计")
	}
	if p0bCount(e, `SELECT count(*) FROM records WHERE activity_id=$1`, id) != 1 {
		t.Fatalf("本场应只有 1 条有效记录，实际 %d", p0bCount(e, `SELECT count(*) FROM records WHERE activity_id=$1`, id))
	}
	st = findActivity(t, e.state(A), id)
	if st["joined"] != true || str(st["enrollment_state"]) != "active" || num(st["enrollment_version"]) != 5 || num(st["count"]) != 1 || len(recordsOf(e.state(A), id)) != 1 {
		t.Fatalf("再次通过后学生展示异常: %v", st)
	}
	if rep := e.ok(http.MethodGet, "/reports/activities?activity_id="+id+"&format=json", admin, nil); num(rep["total"]) != 1 {
		t.Fatalf("重申通过后导出应只有 1 条记录（不重复统计）: %v", rep)
	}
	// 明确拒绝 D 的待审（不占名额），队列清零。
	rj := p0bReview(e, id, str(dr["id"]), C, false, 1)
	if str(rj["enrollment_state"]) != "rejected" || num(rj["pending_count"]) != 0 || num(rj["count"]) != 1 {
		t.Fatalf("拒绝 D 异常: %v", rj)
	}

	// 已通过后的取消沿用原截止规则：截止后不能退出报名，状态与记录不变。
	e.exec(`UPDATE activities SET deadline=$2 WHERE id=$1`, id, e.now().Add(-1*time.Minute))
	e.fail(http.MethodPut, "/activities/"+id+"/enrollment", A, map[string]any{"active": false, "expected_state": "active", "version": 5}, 409, "DEADLINE_PASSED")
	e.fail(http.MethodPut, "/activities/"+id+"/enrollment", A, map[string]any{"active": false}, 409, "DEADLINE_PASSED")
	if row = e.p0bEnroll(id, "U-S04"); row.State != "active" || row.Version != 5 || e.p0bRecords(id, "U-S04") != 1 {
		t.Fatalf("截止后取消失败不应改变已通过报名: %+v", row)
	}
	st = findActivity(t, e.state(A), id)
	if st["joined"] != true || num(st["count"]) != 1 || str(st["enrollment_state"]) != "active" || num(st["enrollment_version"]) != 5 {
		t.Fatalf("截止后取消失败后展示异常: %v", st)
	}
	if afterMin := num(findStudent(t, e.state(A), "U-S04")["minutes"]); afterMin != beforeMin {
		t.Fatalf("报名审核/取消不得影响劳动分钟：before=%d after=%d", beforeMin, afterMin)
	}
}

// ---- 迁移（幂等 last_action）与历史 active 兼容、报名区间边界（T42 的报名侧回归）----

func TestP0BEnrollmentActionMigrationAndLegacy(t *testing.T) {
	e := newTestEnv(t)
	admin, s01, s02 := e.login("admin"), e.login("s01"), e.login("s02")

	// 历史 active（A-107 中 s01 已报名，种子行 last_action=''）保持有效、无需补审；joined 仅 active。
	leg := findActivity(t, e.state(s01), "A-107")
	if leg["joined"] != true || str(leg["enrollment_state"]) != "active" || leg["enrollment_action"] != nil || num(leg["enrollment_version"]) != 1 || num(leg["count"]) != 1 {
		t.Fatalf("历史 active 展示异常: %v", leg)
	}
	legRow := e.p0bEnroll("A-107", "U-S01")
	if legRow.State != "active" || legRow.Action != "" || legRow.Version != 1 {
		t.Fatalf("历史 active 行应保持 active 且 last_action 为空: %+v", legRow)
	}
	if len(recordsOf(e.state(s01), "A-107")) != 1 {
		t.Fatal("历史 active 记录应保持有效")
	}
	// 历史 cancelled（A-CAN1 s02）：空动作兼容读取，不计名额/joined。
	can := findActivity(t, e.state(s02), "A-CAN1")
	if can["joined"] != false || str(can["enrollment_state"]) != "cancelled" || can["enrollment_action"] != nil || num(can["enrollment_version"]) != 2 || num(can["count"]) != 0 {
		t.Fatalf("历史 cancelled 展示异常: %v", can)
	}

	// 模拟旧库没有 last_action 列：运行幂等迁移两遍，不丢数据、不改写历史状态。
	totalBefore := p0bCount(e, `SELECT count(*) FROM enrollments`)
	activeBefore := p0bCount(e, `SELECT count(*) FROM enrollments WHERE state='active'`)
	recsBefore := p0bCount(e, `SELECT count(*) FROM records`)
	e.exec(`ALTER TABLE enrollments DROP COLUMN last_action`)
	ctx := context.Background()
	for i := 1; i <= 2; i++ {
		if err := ensureSchema(ctx, e.app.DB); err != nil {
			t.Fatalf("第 %d 次幂等迁移失败: %v", i, err)
		}
	}
	if n := p0bCount(e, `SELECT count(*) FROM information_schema.columns WHERE table_name='enrollments' AND column_name='last_action'`); n != 1 {
		t.Fatalf("迁移后应存在 last_action 列，实际 %d", n)
	}
	if p0bCount(e, `SELECT count(*) FROM enrollments`) != totalBefore || p0bCount(e, `SELECT count(*) FROM enrollments WHERE state='active'`) != activeBefore || p0bCount(e, `SELECT count(*) FROM records`) != recsBefore {
		t.Fatal("幂等迁移不应丢失报名行/有效状态/记录")
	}
	if row := e.p0bEnroll("A-107", "U-S01"); row.State != "active" || row.Action != "" || row.Version != 1 {
		t.Fatalf("迁移不应改写历史 active 行: %+v", row)
	}
	if row := e.p0bEnroll("A-CAN1", "U-S02"); row.State != "cancelled" || row.Action != "" || row.Version != 2 {
		t.Fatalf("迁移不应改写历史 cancelled 行: %+v", row)
	}
	leg2 := findActivity(t, e.state(s01), "A-107")
	if leg2["joined"] != true || str(leg2["enrollment_state"]) != "active" || leg2["enrollment_action"] != nil || num(leg2["enrollment_version"]) != 1 {
		t.Fatalf("迁移后历史 active 读取异常: %v", leg2)
	}

	// 报名区间边界（服务器时钟）：开放前 SIGNUP_NOT_OPEN、开放后可提交、截止后 DEADLINE_PASSED。
	w := e.p0bWindowOn(1, 10, 0, 12, 0)
	w.SignupStart = e.now().Add(time.Hour).Truncate(time.Second)
	cr := e.ok(http.MethodPost, "/activities", admin, e.p0bBody("未开放边界", 2, []string{"s01"}, w))
	id := str(cr["id"])
	e.fail(http.MethodPut, "/activities/"+id+"/enrollment", s02, map[string]any{"active": true}, 409, "SIGNUP_NOT_OPEN")
	if n := p0bCount(e, `SELECT count(*) FROM enrollments WHERE activity_id=$1 AND student_id='U-S02'`, id); n != 0 {
		t.Fatal("开放前被拒不应留下报名行")
	}
	st0 := findActivity(t, e.state(s02), id)
	if st0["joined"] != false || st0["enrollment_state"] != nil || st0["enrollment_action"] != nil || st0["enrollment_version"] != nil || num(st0["count"]) != 0 {
		t.Fatalf("开放前未报名展示异常: %v", st0)
	}
	e.exec(`UPDATE activities SET signup_start=$2 WHERE id=$1`, id, e.now().Add(-1*time.Second))
	ap := p0bApply(e, id, s02)
	if str(ap["enrollment_state"]) != "pending" || num(ap["version"]) != 1 || ap["joined"] != false || str(ap["enrollment_action"]) != "apply" {
		t.Fatalf("到达开放时刻应允许提交待审申请: %v", ap)
	}
	if row := e.p0bEnroll(id, "U-S02"); row.State != "pending" || row.Action != "apply" || row.Version != 1 {
		t.Fatalf("开放后申请行应记录 last_action=apply: %+v", row)
	}
	// 截止边界：now >= deadline 拒绝新申请；已在截止前提交的待审保留。
	e.exec(`UPDATE activities SET deadline=$2 WHERE id=$1`, id, e.now().Add(-1*time.Second))
	e.fail(http.MethodPut, "/activities/"+id+"/enrollment", e.login("s05"), map[string]any{"active": true}, 409, "DEADLINE_PASSED")
	if n := p0bCount(e, `SELECT count(*) FROM enrollments WHERE activity_id=$1 AND student_id='U-S05'`, id); n != 0 {
		t.Fatal("截止后被拒不应留下报名行")
	}
	if row := e.p0bEnroll(id, "U-S02"); row.State != "pending" || row.Action != "apply" || row.Version != 1 {
		t.Fatalf("截止后原有待审申请不应受影响: %+v", row)
	}
}
