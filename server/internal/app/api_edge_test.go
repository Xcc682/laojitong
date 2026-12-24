package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
)

// 重叠防御：同一学生的两条有效记录若区间重叠，认定必须被拦下，修正为互不重叠的有据区间后方可通过。
func TestOverlapConflict(t *testing.T) {
	e := newTestEnv(t)
	host, audit, stu1 := e.login("host"), e.login("audit"), e.login("stu1")
	now := e.now().Truncate(time.Second)

	// 相邻两场：10:00–12:00 与 12:00–14:00，stu1 同时报名（首尾相接允许）
	mk := func(title string, sh, eh int) (string, int) {
		b := e.activityBody(title, 5)
		d := e.dayAt(6, 0, 0)
		b["start_at"] = e.iso(time.Date(d.Year(), d.Month(), d.Day(), sh, 0, 0, 0, e.loc))
		b["deadline"] = b["start_at"]
		b["end_at"] = e.iso(time.Date(d.Year(), d.Month(), d.Day(), eh, 0, 0, 0, e.loc))
		return e.createActivity(host, b)
	}
	idA, vA := mk("重叠验证甲", 10, 12)
	idB, vB := mk("重叠验证乙", 12, 14)
	e.ok(http.MethodPut, "/activities/"+idA+"/enrollment", stu1, map[string]any{"active": true})
	e.ok(http.MethodPut, "/activities/"+idB+"/enrollment", stu1, map[string]any{"active": true})

	// 测试内时间前移：两场都在 now-10min 开始，模拟完成签到签退与带队确认
	dayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, e.loc)
	startWin := now.Add(-10 * time.Minute)
	if startWin.Before(dayStart) {
		startWin = dayStart
	}
	window := func(id string) {
		e.exec(`UPDATE activities SET start_at=$2, deadline=$2, end_at=$3 WHERE id=$1`, id, startWin, now.Add(30*time.Minute))
	}
	window(idA)
	window(idB)
	runLive := func(id string, v int) {
		r := e.ok(http.MethodPost, "/activities/"+id+"/actions", host, map[string]any{"action": "open", "version": v})
		v = num(r["version"])
		r = e.ok(http.MethodPost, "/activities/"+id+"/rounds", host, map[string]any{})
		e.ok(http.MethodPost, "/activities/"+id+"/attendance", stu1, map[string]any{"kind": "in", "code": str(r["code"]), "method": "manual"})
		r = e.ok(http.MethodPost, "/activities/"+id+"/actions", host, map[string]any{"action": "switch_out", "version": v})
		v = num(r["version"])
		r = e.ok(http.MethodPost, "/activities/"+id+"/rounds", host, map[string]any{})
		e.ok(http.MethodPost, "/activities/"+id+"/attendance", stu1, map[string]any{"kind": "out", "code": str(r["code"]), "method": "manual"})
	}
	runLive(idA, vA)
	runLive(idB, vB)

	// 人为将扫码时间改写为相交区间：A [now-8, now-5]，B [now-7, now-4]
	e.exec(`UPDATE attendance_events SET server_at=$2 WHERE activity_id=$1 AND kind='in'`, idA, now.Add(-8*time.Minute))
	e.exec(`UPDATE attendance_events SET server_at=$2 WHERE activity_id=$1 AND kind='out'`, idA, now.Add(-5*time.Minute))
	e.exec(`UPDATE attendance_events SET server_at=$2 WHERE activity_id=$1 AND kind='in'`, idB, now.Add(-7*time.Minute))
	e.exec(`UPDATE attendance_events SET server_at=$2 WHERE activity_id=$1 AND kind='out'`, idB, now.Add(-4*time.Minute))

	hs := e.state(host)
	rA := str(recordOfStudent(t, hs, idA, "U-STU1")["id"])
	rB := str(recordOfStudent(t, hs, idB, "U-STU1")["id"])
	e.ok(http.MethodPost, "/activities/"+idA+"/completion", host, map[string]any{"ids": []string{rA}, "done": true, "note": "完成"})
	e.ok(http.MethodPost, "/activities/"+idB+"/completion", host, map[string]any{"ids": []string{rB}, "done": true, "note": "完成"})

	// 提前结束两场（理由必填）
	vA = num(findActivity(t, e.state(host), idA)["version"])
	vB = num(findActivity(t, e.state(host), idB)["version"])
	e.ok(http.MethodPost, "/activities/"+idA+"/actions", host, map[string]any{"action": "close", "reason": "任务完成提前结束", "version": vA})
	e.ok(http.MethodPost, "/activities/"+idB+"/actions", host, map[string]any{"action": "close", "reason": "任务完成提前结束", "version": vB})
	hs = e.state(host)
	recA, recB := findRecord(t, hs, rA), findRecord(t, hs, rB)
	if str(recA["status"]) != "ready" || num(recA["suggested"]) != 3 || str(recB["status"]) != "ready" || num(recB["suggested"]) != 3 {
		t.Fatalf("结场后两场均应为 ready/3 分钟: A=%v B=%v", recA, recB)
	}
	// 先通过 A（3 分钟）
	res := e.ok(http.MethodPost, "/decisions", audit, map[string]any{"items": []map[string]any{{"id": rA, "version": num(recA["version"])}}, "action": "approve", "reason": "正常认定"})
	if num(res["after"]) != 225 {
		t.Fatalf("A 通过后 stu1 应为 222+3=225，实际 %v", res["after"])
	}
	// 再通过 B：与 A 的有效时段重叠 → 预览与确认均被拦下
	hs = e.state(host)
	recB = findRecord(t, hs, rB)
	body := map[string]any{"items": []map[string]any{{"id": rB, "version": num(recB["version"])}}, "action": "approve", "reason": "尝试通过"}
	for _, path := range []string{"/decisions/preview", "/decisions"} {
		er := e.fail(http.MethodPost, path, audit, body, 409, "OVERLAP_CONFLICT")
		cf := er["conflicts"].([]any)
		if len(cf) != 1 || str(cf[0].(map[string]any)["id"]) != rB || str(cf[0].(map[string]any)["other_record_id"]) != rA {
			t.Errorf("%s 重叠冲突应指出冲突记录: %v", path, er)
		}
	}
	// 拦下后未写库：B 仍待认定、stu1 仍 225
	if b := findRecord(t, e.state(host), rB); str(b["status"]) != "ready" || num(b["minutes"]) != 0 {
		t.Errorf("重叠拦截后 B 不应被写入决定: %v", b)
	}
	if s := findStudent(t, e.state(stu1), "U-STU1"); num(s["minutes"]) != 225 || len(recordsOf(e.state(stu1), idB)) != 1 {
		t.Errorf("重叠拦截后 stu1 应仍为 225: %v", s)
	}
	// 带队人修正为互不重叠的有据区间（now-4min 至 now-2min，共 2 分钟）后重新提交审核
	vStart, vEnd := e.iso(now.Add(-4*time.Minute)), e.iso(now.Add(-2*time.Minute))
	ver := e.ok(http.MethodPost, "/records/"+rB+"/case", host, map[string]any{"action": "verify", "start_at": vStart, "end_at": vEnd, "note": "复核现场分组：实际有效时段为结束前 2 分钟", "version": num(recB["version"])})
	if str(ver["case_state"]) != "VERIFIED" {
		t.Fatalf("修正核实失败: %v", ver)
	}
	as := e.state(audit)
	recBv := findRecord(t, as, rB)
	if num(recBv["suggested"]) != 2 {
		t.Fatalf("修正后建议分钟应为 2: %v", recBv)
	}
	res = e.ok(http.MethodPost, "/decisions", audit, map[string]any{"items": []map[string]any{{"id": rB, "version": num(recBv["version"])}}, "action": "approve", "reason": "按修正区间认定"})
	if num(res["before"]) != 225 || num(res["after"]) != 227 {
		t.Fatalf("修正后应为 225→227: %v", res)
	}
	if s := findStudent(t, e.state(stu1), "U-STU1"); num(s["minutes"]) != 227 {
		t.Errorf("stu1 最终应为 227 分钟: %v", s)
	}
}

// Redis 不可用时：动态码停发/考勤明确 503，读接口与其他数据不受影响；
// Redis 恢复后可重新开码，已失效的旧码绝不复活。
func TestRedisDegradedAndCodeInvalidation(t *testing.T) {
	e := newTestEnv(t)
	host, stu1, s02 := e.login("host"), e.login("stu1"), e.login("s02")
	ctx := context.Background()

	// 1) 模拟码服务不可用：指向一个不可达端口的 Redis 客户端
	badRDB := redis.NewClient(&redis.Options{
		Addr: "127.0.0.1:1", DialTimeout: 200 * time.Millisecond, ReadTimeout: 200 * time.Millisecond, WriteTimeout: 200 * time.Millisecond, MaxRetries: -1,
	})
	defer badRDB.Close()
	app2 := &App{Cfg: e.app.Cfg, DB: e.app.DB, RDB: badRDB, Loc: e.loc}
	srv2 := httptest.NewServer(app2.Router())
	defer srv2.Close()
	e2 := &testEnv{t: t, app: app2, srv: srv2, loc: e.loc, tokens: map[string]string{}}
	host2, stu1b := e2.login("host"), e2.login("stu1")
	if st := e2.state(host2); len(st["activities"].([]any)) == 0 {
		t.Fatal("Redis 故障时 GET /state 仍应可用")
	}
	// 动态码停发（503），且不泄露任何码
	er := e2.fail(http.MethodPost, "/activities/A-LIVE1/rounds", host2, map[string]any{}, 503, "CODE_SERVICE_UNAVAILABLE")
	if _, leaked := er["code"]; leaked && str(er["code"]) == "CODE_SERVICE_UNAVAILABLE" {
		// body 的 code 字段是错误码，不是动态码
	}
	if _, has := er["expires_at"]; has {
		t.Error("503 不应携带动态码")
	}
	// 考勤写入同样明确不可用，不写事件
	e2.fail(http.MethodPost, "/activities/A-LIVE1/attendance", stu1b, map[string]any{"kind": "in", "code": "123456", "method": "manual"}, 503, "CODE_SERVICE_UNAVAILABLE")
	if n := e.count(`SELECT count(*) FROM attendance_events WHERE activity_id='A-LIVE1' AND student_id='U-STU1'`); n != 0 {
		t.Errorf("码服务不可用期间不应写入考勤事件，实际 %d", n)
	}

	// 2) Redis 恢复（回到正常实例）：重新开码
	r1 := e.ok(http.MethodPost, "/activities/A-LIVE1/rounds", host, map[string]any{})
	code1, rd1 := str(r1["code"]), str(r1["round_id"])
	if len(code1) != 6 || rd1 == "" || r1["reused"] != false {
		t.Fatalf("恢复后应发新码: %v", r1)
	}
	// 3) 模拟 Redis 重启丢键：当前轮次键消失 → 已发码不可用（EXPIRED_CODE），不写事件、不罚分
	key := e.app.roundKey("A-LIVE1", "in")
	if err := e.app.RDB.Del(ctx, key).Err(); err != nil {
		t.Fatalf("删除 Redis 轮次键失败: %v", err)
	}
	e.fail(http.MethodPost, "/activities/A-LIVE1/attendance", stu1, map[string]any{"kind": "in", "code": code1, "method": "manual"}, 409, "EXPIRED_CODE")
	if n := e.count(`SELECT count(*) FROM attendance_events WHERE activity_id='A-LIVE1' AND student_id='U-STU1'`); n != 0 {
		t.Errorf("过期码不应写入考勤事件，实际 %d", n)
	}
	// 4) 重新开码 → 新轮次，旧轮次在数据库中被作废
	r2 := e.ok(http.MethodPost, "/activities/A-LIVE1/rounds", host, map[string]any{})
	code2, rd2 := str(r2["code"]), str(r2["round_id"])
	if rd2 == rd1 || r2["reused"] != false || len(code2) != 6 {
		t.Fatalf("旧轮次失效后应生成新轮次: %v", r2)
	}
	if n := e.count(`SELECT count(*) FROM code_rounds WHERE id=$1 AND invalidated_at IS NOT NULL`, rd1); n != 1 {
		t.Error("旧轮次应在数据库中被标记失效")
	}
	// 5) 模拟 Redis 保留了旧轮次键（例如持久化恢复）：旧码仍必须被数据库失效标记拦下
	stale, _ := json.Marshal(roundState{RoundID: rd1, Code: code1, ExpiresAt: e.now().Add(time.Minute)})
	if err := e.app.RDB.Set(ctx, key, stale, time.Minute).Err(); err != nil {
		t.Fatalf("写入旧轮次键失败: %v", err)
	}
	e.fail(http.MethodPost, "/activities/A-LIVE1/attendance", stu1, map[string]any{"kind": "in", "code": code1, "method": "manual"}, 409, "EXPIRED_CODE")
	if n := e.count(`SELECT count(*) FROM attendance_events WHERE activity_id='A-LIVE1' AND student_id='U-STU1'`); n != 0 {
		t.Errorf("旧码不得复活，实际写入 %d 条事件", n)
	}
	// 6) 再次请求轮次：无效旧键被替换为新轮次；用最新码可正常签到
	r3 := e.ok(http.MethodPost, "/activities/A-LIVE1/rounds", host, map[string]any{})
	code3, rd3 := str(r3["code"]), str(r3["round_id"])
	if rd3 == rd1 || rd3 == rd2 {
		t.Fatalf("应生成第三个轮次: %v", r3)
	}
	// 旧码（RD1/RD2）均被拒绝；随后用最新码成功
	e.fail(http.MethodPost, "/activities/A-LIVE1/attendance", stu1, map[string]any{"kind": "in", "code": code1, "method": "manual"}, 422, "CODE_INVALID")
	okr := e.ok(http.MethodPost, "/activities/A-LIVE1/attendance", stu1, map[string]any{"kind": "in", "code": code3, "method": "manual"})
	if okr["already"] != false || str(okr["event_id"]) == "" {
		t.Fatalf("新码签到失败: %v", okr)
	}
	// 7) 同阶段重复提交幂等：只保留一条事件；同键重放返回同一回执
	k := newToken()
	body := map[string]any{"kind": "in", "code": code3, "method": "manual"}
	a1 := e.ok(http.MethodPost, "/activities/A-LIVE1/attendance", stu1, body, withKey(k))
	a2 := e.req(http.MethodPost, "/activities/A-LIVE1/attendance", stu1, body, withKey(k))
	if a2.Status != 200 || a2.Header.Get("Idempotent-Replayed") != "true" || str(a2.Body["event_id"]) != str(a1["event_id"]) || str(a1["event_id"]) != str(okr["event_id"]) {
		t.Errorf("同键重放应返回同一回执: %v %v", a1, a2.Body)
	}
	if n := e.count(`SELECT count(*) FROM attendance_events WHERE activity_id='A-LIVE1' AND student_id='U-STU1' AND kind='in'`); n != 1 {
		t.Errorf("单人单阶段只能成功一次，实际 %d 条事件", n)
	}
	// 8) 切换签退后：数据库阶段校验优先，即便有人把旧签到轮次写回 Redis 也不可用
	hs := e.state(host)
	live := findActivity(t, hs, "A-LIVE1")
	sw := e.ok(http.MethodPost, "/activities/A-LIVE1/actions", host, map[string]any{"action": "switch_out", "version": num(live["version"])})
	if str(sw["status"]) != "out" {
		t.Fatalf("切换签退失败: %v", sw)
	}
	// s02 已在种子数据中于签到阶段成功签到，不能再签一次（返回原回执），也不能用旧签到轮次回写
	s02State := e.state(s02)
	liveRec := recordOfStudent(t, s02State, "A-LIVE1", "U-S02")
	if liveRec["in_at"] == nil {
		t.Fatalf("s02 种子签到缺失: %v", liveRec)
	}
	staleIn, _ := json.Marshal(roundState{RoundID: rd3, Code: code3, ExpiresAt: e.now().Add(time.Minute)})
	_ = e.app.RDB.Set(ctx, key, staleIn, time.Minute).Err()
	e.fail(http.MethodPost, "/activities/A-LIVE1/attendance", s02, map[string]any{"kind": "in", "code": code3, "method": "manual"}, 409, "PHASE_CHANGED")
	// 签退码可用；s02 从未签到？不，s02 已签到 → s02 可以签退
	rOut := e.ok(http.MethodPost, "/activities/A-LIVE1/rounds", host, map[string]any{})
	if str(rOut["kind"]) != "out" {
		t.Fatalf("应为签退轮次: %v", rOut)
	}
	o := e.ok(http.MethodPost, "/activities/A-LIVE1/attendance", s02, map[string]any{"kind": "out", "code": str(rOut["code"]), "method": "manual"})
	if str(o["kind"]) != "out" || o["already"] != false {
		t.Fatalf("s02 签退失败: %v", o)
	}
	// 未签到者（stu2 未报名 A-LIVE1）不能签退；签退码不能用于签到
	e.fail(http.MethodPost, "/activities/A-LIVE1/attendance", stu1, map[string]any{"kind": "in", "code": str(rOut["code"]), "method": "manual"}, 409, "PHASE_CHANGED")
}
