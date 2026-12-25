package app

import (
	"bytes"
	"context"
	"encoding/csv"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

func (e *testEnv) count(sql string, args ...any) int {
	e.t.Helper()
	var n int
	if err := e.app.DB.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		e.t.Fatalf("计数查询失败: %v\nSQL: %s", err, sql)
	}
	return n
}

func parseCSV(t *testing.T, raw []byte) [][]string {
	t.Helper()
	if !bytes.HasPrefix(raw, []byte{0xEF, 0xBB, 0xBF}) {
		t.Fatalf("CSV 缺少 UTF-8 BOM，前 16 字节: % x", raw[:minInt(16, len(raw))])
	}
	r := csv.NewReader(bytes.NewReader(raw[3:]))
	r.FieldsPerRecord = -1
	rows, err := r.ReadAll()
	if err != nil {
		t.Fatalf("解析 CSV 失败: %v", err)
	}
	return rows
}

func colIndex(t *testing.T, header []string, name string) int {
	t.Helper()
	for i, h := range header {
		if h == name {
			return i
		}
	}
	t.Fatalf("CSV 表头缺少列 %q: %v", name, header)
	return -1
}

// ---- 用例：漏签退 → 核对 → 核实 → 认定 → 授分 → 更正 → 复核撤销（数据组 B）----

func TestMissingCheckoutCaseToCreditAndCorrection(t *testing.T) {
	e := newTestEnv(t)
	host, audit, stu1, stu2 := e.login("host"), e.login("audit"), e.login("stu1"), e.login("stu2")

	s2 := e.state(stu2)
	rec := recordOfStudent(t, s2, "A-B01", "U-STU2")
	recID := str(rec["id"])
	if str(rec["status"]) != "exception" || num(rec["suggested"]) != 0 || str(rec["anomaly"]) != "缺签退" {
		t.Fatalf("初始记录不符合预期: %v", rec)
	}
	if st := findStudent(t, s2, "U-STU2"); num(st["minutes"]) != 375 || str(st["credit"]) != "below" {
		t.Fatalf("stu2 初始 375/below: %v", st)
	}

	// 权限与字段校验
	e.fail(http.MethodPost, "/records/"+recID+"/case", host, map[string]any{"action": "submit", "start_at": e.iso(e.dayAt(-1, 14, 0)), "end_at": e.iso(e.dayAt(-1, 15, 45)), "note": "带队人不能代学生提交", "version": num(rec["version"])}, 403, "FORBIDDEN")
	e.fail(http.MethodPost, "/records/"+recID+"/case", stu1, map[string]any{"action": "submit", "start_at": e.iso(e.dayAt(-1, 14, 0)), "end_at": e.iso(e.dayAt(-1, 15, 45)), "note": "他人不能提交核对申请", "version": num(rec["version"])}, 404, "NOT_FOUND")
	e.fail(http.MethodPost, "/records/R-NOPE/case", stu2, map[string]any{"action": "submit", "start_at": e.iso(e.dayAt(-1, 14, 0)), "end_at": e.iso(e.dayAt(-1, 15, 45)), "note": "不存在的记录测试", "version": 1}, 404, "NOT_FOUND")
	e.fail(http.MethodPost, "/records/"+recID+"/case", stu2, map[string]any{"action": "submit", "start_at": e.iso(e.dayAt(-1, 14, 0)), "end_at": e.iso(e.dayAt(-1, 15, 45)), "note": "太短", "version": num(rec["version"])}, 422, "VALIDATION_ERROR")
	e.fail(http.MethodPost, "/records/"+recID+"/case", stu2, map[string]any{"action": "submit", "start_at": e.iso(e.dayAt(-1, 15, 45)), "end_at": e.iso(e.dayAt(-1, 14, 0)), "note": "起止时间逆序应被拒绝", "version": num(rec["version"])}, 422, "VALIDATION_ERROR")
	e.fail(http.MethodPost, "/records/"+recID+"/case", stu2, map[string]any{"action": "submit", "start_at": e.iso(e.dayAt(-1, 14, 0)), "end_at": e.iso(e.dayAt(-1, 15, 45)), "note": "版本号过期测试内容", "version": num(rec["version"]) + 7}, 409, "STALE_VERSION")
	e.fail(http.MethodPost, "/records/"+recID+"/case", audit, map[string]any{"action": "submit", "start_at": e.iso(e.dayAt(-1, 14, 0)), "end_at": e.iso(e.dayAt(-1, 15, 45)), "note": "审核人不能提交申请", "version": num(rec["version"])}, 403, "FORBIDDEN")

	e.fail(http.MethodPost, "/records/"+recID+"/case", stu2, map[string]any{"action": "submit", "start_at": e.iso(e.dayAt(-1, 14, 0)), "end_at": e.iso(e.dayAt(-1, 15, 45)), "note": "缺少现场照片应被拒绝", "version": num(rec["version"])}, 422, "VALIDATION_ERROR")

	// 1) 学生提交核对申请（须附现场照片）
	v14, v1545 := e.iso(e.dayAt(-1, 14, 0)), e.iso(e.dayAt(-1, 15, 45))
	evImgs := []string{"/api/v1/uploads/evidence/EVI-test-01.jpg"}
	sub := e.ok(http.MethodPost, "/records/"+recID+"/case", stu2, map[string]any{
		"action": "submit", "start_at": v14, "end_at": v1545,
		"note": "结束时手机没电，15:45 交还工具后离开，请核对", "evidence_images": evImgs, "version": num(rec["version"]),
	})
	caseID := str(sub["case_id"])
	if caseID == "" || str(sub["case_state"]) != "SUBMITTED" || str(sub["status"]) != "submitted" {
		t.Fatalf("提交核对申请响应不正确: %v", sub)
	}
	recV := num(sub["version"])
	// 同一记录只能有一个在途申请
	e.fail(http.MethodPost, "/records/"+recID+"/case", stu2, map[string]any{
		"action": "submit", "start_at": v14, "end_at": v1545, "note": "重复提交应被拒绝", "evidence_images": evImgs, "version": recV,
	}, 409, "CASE_PENDING")
	// 原签退仍缺失，未审不加分
	rNow := findRecord(t, e.state(stu2), recID)
	if str(rNow["status"]) != "submitted" || rNow["out_at"] != nil || num(rNow["minutes"]) != 0 || num(rNow["suggested"]) != 0 {
		t.Errorf("提交后记录不应改变原始考勤或加分: %v", rNow)
	}
	if st := findStudent(t, e.state(stu2), "U-STU2"); num(st["minutes"]) != 375 {
		t.Errorf("提交申请不应改变有效分钟: %v", st)
	}

	// 2) 带队人退回（须填写原因），学生按缺少项目补充，复用单号
	hRec := findRecord(t, e.state(host), recID)
	if str(hRec["case_note"]) != "结束时手机没电，15:45 交还工具后离开，请核对" || str(hRec["proposed_end"]) != v1545 {
		t.Errorf("带队人端应看到学生提交内容: %v", hRec)
	}
	e.fail(http.MethodPost, "/records/"+recID+"/case", host, map[string]any{"action": "return", "note": "", "version": num(hRec["version"])}, 422, "VALIDATION_ERROR")
	e.fail(http.MethodPost, "/records/"+recID+"/case", stu1, map[string]any{"action": "return", "note": "无关学生不能退回", "version": num(hRec["version"])}, 403, "FORBIDDEN")
	ret := e.ok(http.MethodPost, "/records/"+recID+"/case", host, map[string]any{"action": "return", "note": "请补充交还工具的具体时间与见证人", "version": num(hRec["version"])})
	if str(ret["case_state"]) != "NEEDS_INFO" || str(ret["status"]) != "returned" || str(ret["case_id"]) != caseID {
		t.Fatalf("退回响应不正确: %v", ret)
	}
	// 退回待补充期间不能再退回/核实前不能直接通过
	recRet := findRecord(t, e.state(stu2), recID)
	if str(recRet["status"]) != "returned" || str(recRet["reason"]) != "请补充交还工具的具体时间与见证人" || str(recRet["proposed_start"]) != v14 || str(recRet["proposed_end"]) != v1545 || str(recRet["case_note"]) == "" {
		t.Errorf("退回后应保留原字段与退回原因: %v", recRet)
	}
	e.fail(http.MethodPost, "/decisions", audit, map[string]any{"items": []map[string]any{{"id": recID, "version": num(recRet["version"])}}, "action": "approve"}, 409, "INVALID_STATE")
	// 学生补充
	sup := e.ok(http.MethodPost, "/records/"+recID+"/case", stu2, map[string]any{
		"action": "submit", "start_at": v14, "end_at": v1545,
		"note": "结束时手机没电；15:45 在渭庄服务站交还扫帚和垃圾夹，带队老师在场", "evidence_images": evImgs, "version": num(recRet["version"]),
	})
	if str(sup["case_id"]) != caseID || str(sup["case_state"]) != "SUBMITTED" {
		t.Fatalf("补充应复用同一单号: %v", sup)
	}
	// 事件轨迹：submit、return、supplement 三条，原文均保留
	if n := e.count(`SELECT count(*) FROM case_events WHERE case_id=$1`, caseID); n != 3 {
		t.Errorf("核对单事件应为 3 条（提交、退回、补充），实际 %d", n)
	}
	// 在途仍只有一张单
	if n := e.count(`SELECT count(*) FROM cases WHERE record_id=$1 AND state IN ('SUBMITTED','NEEDS_INFO','VERIFIED')`, recID); n != 1 {
		t.Errorf("在途申请应只有 1 张，实际 %d", n)
	}

	// 3) 带队人填写核实意见（区间、依据）；没有依据不得核实
	hRec = findRecord(t, e.state(host), recID)
	e.fail(http.MethodPost, "/records/"+recID+"/case", host, map[string]any{"action": "verify", "start_at": v14, "end_at": v1545, "note": "", "version": num(hRec["version"])}, 422, "VALIDATION_ERROR")
	e.fail(http.MethodPost, "/records/"+recID+"/case", host, map[string]any{"action": "verify", "start_at": e.iso(e.dayAt(-2, 14, 0)), "end_at": e.iso(e.dayAt(-2, 15, 45)), "note": "日期不符应被拒绝", "version": num(hRec["version"])}, 422, "VALIDATION_ERROR")
	e.fail(http.MethodPost, "/records/"+recID+"/case", audit, map[string]any{"action": "verify", "start_at": v14, "end_at": v1545, "note": "审核人不能代带队核实", "version": num(hRec["version"])}, 403, "FORBIDDEN")
	ver := e.ok(http.MethodPost, "/records/"+recID+"/case", host, map[string]any{
		"action": "verify", "start_at": v14, "end_at": v1545,
		"note": "当日工具归还单显示 15:45 交还扫帚与垃圾夹，现场见证", "version": num(hRec["version"]),
	})
	if str(ver["case_state"]) != "VERIFIED" || str(ver["status"]) != "verified" {
		t.Fatalf("核实响应不正确: %v", ver)
	}
	// 已提交学院审核后不能重复核实
	e.fail(http.MethodPost, "/records/"+recID+"/case", host, map[string]any{"action": "verify", "start_at": v14, "end_at": v1545, "note": "重复核实", "version": num(ver["version"])}, 409, "INVALID_STATE")

	// 4) 学院审核：预览不写库；通过以核实区间优先
	aRec := findRecord(t, e.state(audit), recID)
	if str(aRec["status"]) != "verified" || num(aRec["suggested"]) != 105 || str(aRec["evidence"]) == "" || str(aRec["time_source"]) != "" {
		t.Fatalf("待审记录字段不正确: %v", aRec)
	}
	pv := e.ok(http.MethodPost, "/decisions/preview", audit, map[string]any{"items": []map[string]any{{"id": recID, "version": num(aRec["version"])}}, "action": "approve", "reason": ""})
	if num(pv["before"]) != 375 || num(pv["after"]) != 480 || str(pv["rule_version"]) != "DEMO-1" {
		t.Fatalf("预览应为 375→480: %v", pv)
	}
	stu0 := pv["students"].([]any)[0].(map[string]any)
	if str(stu0["after_credit"]) != "eligible" || num(stu0["remaining_after"]) != 0 || num(stu0["after_credit_hundredths"]) != 0 {
		t.Errorf("预览学分状态不正确: %v", stu0)
	}
	it0 := pv["items"].([]any)[0].(map[string]any)
	if num(it0["after_minutes"]) != 105 || str(it0["source"]) != "verified" || str(it0["start_at"]) != v14 || str(it0["end_at"]) != v1545 {
		t.Errorf("预览条目不正确: %v", it0)
	}
	pvRej := e.ok(http.MethodPost, "/decisions/preview", audit, map[string]any{"items": []map[string]any{{"id": recID, "version": num(aRec["version"])}}, "action": "reject", "reason": ""})
	if num(pvRej["before"]) != 375 || num(pvRej["after"]) != 375 {
		t.Errorf("预览不予认定应为 375→375: %v", pvRej)
	}
	// 预览未写库
	if after := findRecord(t, e.state(audit), recID); num(after["version"]) != num(aRec["version"]) || str(after["status"]) != "verified" {
		t.Errorf("预览不应修改记录: %v", after)
	}
	// 旧版本拒绝；非审核人拒绝
	e.fail(http.MethodPost, "/decisions/preview", audit, map[string]any{"items": []map[string]any{{"id": recID, "version": num(aRec["version"]) + 1}}, "action": "approve"}, 409, "STALE_VERSION")
	e.fail(http.MethodPost, "/decisions", host, map[string]any{"items": []map[string]any{{"id": recID, "version": num(aRec["version"])}}, "action": "approve"}, 403, "FORBIDDEN")
	if after := findRecord(t, e.state(audit), recID); str(after["status"]) != "verified" {
		t.Errorf("非审核人的请求不应生效")
	}
	dec := e.ok(http.MethodPost, "/decisions", audit, map[string]any{"items": []map[string]any{{"id": recID, "version": num(aRec["version"])}}, "action": "approve", "reason": "核实依据充分"})
	if num(dec["before"]) != 375 || num(dec["after"]) != 480 || len(dec["decision_ids"].([]any)) != 1 {
		t.Fatalf("认定响应不正确: %v", dec)
	}
	dec1 := str(dec["decision_ids"].([]any)[0])
	decItem := dec["items"].([]any)[0].(map[string]any)
	if num(decItem["minutes"]) != 105 || str(decItem["status"]) != "approved" {
		t.Errorf("认定条目不正确: %v", decItem)
	}
	// 学生端：原签退仍为缺失；有效时段 14:00–15:45 人工核实；累计 480、差 0、达标待认定
	s2 = e.state(stu2)
	st2 := findStudent(t, s2, "U-STU2")
	if num(st2["minutes"]) != 480 || str(st2["credit"]) != "eligible" {
		t.Fatalf("stu2 认定后应为 480/eligible: %v", st2)
	}
	recAfter := findRecord(t, s2, recID)
	if str(recAfter["status"]) != "approved" || recAfter["out_at"] != nil || num(recAfter["minutes"]) != 105 || str(recAfter["time_source"]) != "verified" ||
		str(recAfter["effective_start"]) != v14 || str(recAfter["effective_end"]) != v1545 || str(recAfter["evidence"]) == "" {
		t.Errorf("认定后记录字段不正确: %v", recAfter)
	}
	// 未点授分前有效学分为 0：导出 已授分人数=0、已达标人数=1
	rep := e.ok(http.MethodGet, "/reports/terms?format=json&class_name="+url.QueryEscape("24会计1班"), audit, nil)
	row0 := rep["rows"].([]any)[0].(map[string]any)
	if num(row0["reached"]) != 1 || num(row0["granted"]) != 0 || num(row0["minutes_total"]) != 822 {
		t.Errorf("未授分前汇总应为 达标1/授分0/合计822: %v", row0)
	}

	// 5) 学院授分：0.50 学分（50 百分之一学分）；重复点击返回同一结果
	e.fail(http.MethodPost, "/credits", audit, map[string]any{"student_id": "U-STU2", "version": num(st2["version"]) + 9, "action": "grant", "reason": "版本过期"}, 409, "STALE_VERSION")
	g1 := e.ok(http.MethodPost, "/credits", audit, map[string]any{"student_id": "U-STU2", "version": num(st2["version"]), "action": "grant", "reason": "达标认定 0.50 学分"})
	if g1["credit"] != "granted" || num(g1["credit_hundredths"]) != 50 || g1["already"] != false || len(g1["basis_decision_ids"].([]any)) != 4 {
		t.Fatalf("授分响应不正确: %v", g1)
	}
	g2 := e.ok(http.MethodPost, "/credits", audit, map[string]any{"student_id": "U-STU2", "version": num(g1["version"]), "action": "grant", "reason": "重复点击"})
	if g2["credit"] != "granted" || g2["already"] != true || num(g2["revision"]) != num(g1["revision"]) || num(g2["credit_hundredths"]) != 50 {
		t.Errorf("重复授分应返回同一结果: %v", g2)
	}
	if n := e.count(`SELECT count(*) FROM credit_decisions WHERE student_id='U-STU2' AND action='grant'`); n != 1 {
		t.Errorf("重复点击不应写入新的授分决定，实际 %d 条", n)
	}
	if n := e.count(`SELECT count(*) FROM credit_decisions WHERE student_id='U-STU2'`); n != 1 {
		t.Errorf("学分决定应只有 1 条，实际 %d", n)
	}
	// 授分后导出：已达标 1、已授分 1
	rep = e.ok(http.MethodGet, "/reports/terms?format=json&class_name="+url.QueryEscape("24会计1班"), audit, nil)
	row0 = rep["rows"].([]any)[0].(map[string]any)
	if num(row0["reached"]) != 1 || num(row0["granted"]) != 1 || num(row0["pending"]) != 0 {
		t.Errorf("授分后汇总不正确: %v", row0)
	}

	// 6) 授分后纠错：带队人补充工具交接记录后填写新核实意见 15:30（记录进入待学院复核，旧值仍有效）
	hRec = findRecord(t, e.state(host), recID)
	if str(hRec["status"]) != "approved" || num(hRec["minutes"]) != 105 {
		t.Fatalf("更正前记录应为 approved/105: %v", hRec)
	}
	v1530 := e.iso(e.dayAt(-1, 15, 30))
	// 先测试“驳回异议则旧值不变”分支
	e.ok(http.MethodPost, "/records/"+recID+"/case", host, map[string]any{"action": "verify", "start_at": v14, "end_at": v1530, "note": "复核分区工具交还单，实际交还时间为 15:30", "version": num(hRec["version"])})
	aRec = findRecord(t, e.state(audit), recID)
	if str(aRec["status"]) != "verified" || num(aRec["minutes"]) != 105 || num(aRec["suggested"]) != 90 || str(aRec["time_source"]) != "verified" {
		t.Fatalf("更正待审时应保留旧有效值 105 且建议 90: %v", aRec)
	}
	pvKeep := e.ok(http.MethodPost, "/decisions/preview", audit, map[string]any{"items": []map[string]any{{"id": recID, "version": num(aRec["version"])}}, "action": "reject", "reason": "依据不足"})
	if num(pvKeep["before"]) != 480 || num(pvKeep["after"]) != 480 || str(pvKeep["students"].([]any)[0].(map[string]any)["after_credit"]) != "granted" {
		t.Errorf("驳回更正预览应保持 480/granted: %v", pvKeep)
	}
	// 审核人退回待补充 → 带队人重新核实 → 学生无法绕过
	e.ok(http.MethodPost, "/records/"+recID+"/case", audit, map[string]any{"action": "return", "note": "请补充交接单编号", "version": num(aRec["version"])})
	recRet2 := findRecord(t, e.state(host), recID)
	if str(recRet2["status"]) != "returned" || num(recRet2["minutes"]) != 105 {
		t.Fatalf("审核退回后应保留旧有效值: %v", recRet2)
	}
	reVer := e.ok(http.MethodPost, "/records/"+recID+"/case", host, map[string]any{"action": "verify", "start_at": v14, "end_at": v1530, "note": "复核分区工具交还单（编号 GJ-1221-03），实际交还时间为 15:30", "version": num(recRet2["version"])})
	if str(reVer["case_state"]) != "VERIFIED" {
		t.Fatalf("退回后带队人重新核实失败: %v", reVer)
	}
	aRec = findRecord(t, e.state(audit), recID)
	// 预览：480 → 465，学分由 granted → pending（有效学分暂停统计）
	pv2 := e.ok(http.MethodPost, "/decisions/preview", audit, map[string]any{"items": []map[string]any{{"id": recID, "version": num(aRec["version"])}}, "action": "approve", "reason": "按复核依据更正为 15:30"})
	if num(pv2["before"]) != 480 || num(pv2["after"]) != 465 {
		t.Fatalf("更正预览应为 480→465: %v", pv2)
	}
	stP := pv2["students"].([]any)[0].(map[string]any)
	if str(stP["before_credit"]) != "granted" || str(stP["after_credit"]) != "pending" || num(stP["after_credit_hundredths"]) != 0 || num(stP["remaining_after"]) != 15 || num(stP["version"]) != num(g1["version"]) {
		t.Errorf("更正预览学分变化不正确: %v", stP)
	}
	itP := pv2["items"].([]any)[0].(map[string]any)
	if num(itP["before_minutes"]) != 105 || num(itP["after_minutes"]) != 90 {
		t.Errorf("更正预览条目不正确: %v", itP)
	}
	// 预览取消：仍为 480
	s2 = e.state(stu2)
	if num(findStudent(t, s2, "U-STU2")["minutes"]) != 480 || str(findStudent(t, s2, "U-STU2")["credit"]) != "granted" {
		t.Errorf("取消预览不应改变数据")
	}
	// 确认更正
	corr := e.ok(http.MethodPost, "/decisions", audit, map[string]any{"items": []map[string]any{{"id": recID, "version": num(aRec["version"])}}, "action": "approve", "reason": "按复核依据更正为 15:30"})
	if num(corr["before"]) != 480 || num(corr["after"]) != 465 {
		t.Fatalf("更正决定 480→465 不正确: %v", corr)
	}
	dec2 := str(corr["decision_ids"].([]any)[0])
	// 旧版本再次提交 → STALE_VERSION
	e.fail(http.MethodPost, "/decisions", audit, map[string]any{"items": []map[string]any{{"id": recID, "version": num(aRec["version"])}}, "action": "approve", "reason": "旧表单重复提交"}, 409, "STALE_VERSION")
	// 三处必须同为 465：学生 state、审核人 state、导出
	s2 = e.state(stu2)
	st2 = findStudent(t, s2, "U-STU2")
	if num(st2["minutes"]) != 465 || str(st2["credit"]) != "pending" {
		t.Fatalf("更正后 stu2 应为 465/pending: %v", st2)
	}
	recAfter = findRecord(t, s2, recID)
	if str(recAfter["status"]) != "approved" || num(recAfter["minutes"]) != 90 || str(recAfter["effective_start"]) != v14 || str(recAfter["effective_end"]) != v1530 || str(recAfter["decision_id"]) != dec2 {
		t.Errorf("更正后记录应为 90 分钟、决定 %s: %v", dec2, recAfter)
	}
	// 原始签退仍未采集；旧决定仍可查、未被覆写
	if recAfter["out_at"] != nil {
		t.Error("更正后原始签退仍应显示未采集")
	}
	if n := e.count(`SELECT count(*) FROM decisions WHERE record_id=$1 AND action='approve'`, recID); n != 2 {
		t.Errorf("应保留两条通过决定（旧版+新版），实际 %d", n)
	}
	if n := e.count(`SELECT count(*) FROM decisions WHERE id=$1 AND minutes=105 AND record_id=$2`, dec1, recID); n != 1 {
		t.Error("旧决定 D1（105 分钟）应仍可查且未被覆写")
	}
	rep = e.ok(http.MethodGet, "/reports/terms?format=json&class_name="+url.QueryEscape("24会计1班"), audit, nil)
	row0 = rep["rows"].([]any)[0].(map[string]any)
	if num(row0["minutes_total"]) != 807 || num(row0["reached"]) != 0 || num(row0["granted"]) != 0 || num(row0["pending"]) != 1 {
		t.Errorf("更正后汇总应为 合计807/达标0/授分0/待复核1: %v", row0)
	}
	// 待复核未达标时不能重新确认，只能撤销
	e.fail(http.MethodPost, "/credits", audit, map[string]any{"student_id": "U-STU2", "version": num(st2["version"]), "action": "grant", "reason": "尝试重新确认"}, 409, "NOT_ELIGIBLE")
	e.fail(http.MethodPost, "/credits", audit, map[string]any{"student_id": "U-STU2", "version": num(st2["version"]), "action": "revoke", "reason": ""}, 422, "VALIDATION_ERROR")
	rv := e.ok(http.MethodPost, "/credits", audit, map[string]any{"student_id": "U-STU2", "version": num(st2["version"]), "action": "revoke", "reason": "更正后 465 分钟未达 480 分钟门槛，撤销学分"})
	if rv["credit"] != "revoked" || str(rv["state_before"]) != "pending" || num(rv["credit_hundredths"]) != 0 {
		t.Fatalf("撤销响应不正确: %v", rv)
	}
	s2 = e.state(stu2)
	st2 = findStudent(t, s2, "U-STU2")
	if str(st2["credit"]) != "revoked" || num(st2["minutes"]) != 465 {
		t.Errorf("撤销后 stu2 应为 revoked/465: %v", st2)
	}
	// 学分决定历史：grant + revoke 共 2 条，旧决定保留
	if n := e.count(`SELECT count(*) FROM credit_decisions WHERE student_id='U-STU2'`); n != 2 {
		t.Errorf("学分变更历史应为 2 条，实际 %d", n)
	}
	// 撤销后未达标不能直接再授分
	e.fail(http.MethodPost, "/credits", audit, map[string]any{"student_id": "U-STU2", "version": num(st2["version"]), "action": "grant", "reason": "未达标尝试"}, 409, "NOT_ELIGIBLE")
	// 导出明细与汇总一致
	repA := e.ok(http.MethodGet, "/reports/activities?format=json&activity_id=A-B01", audit, nil)
	var sum int
	for _, r := range repA["rows"].([]any) {
		m := r.(map[string]any)
		sum += num(m["minutes"])
		if str(m["student_id"]) == "U-STU2" {
			if num(m["minutes"]) != 90 || str(m["time_source"]) != "人工核实" || str(m["decision_id"]) != dec2 || num(m["revision"]) != 2 {
				t.Errorf("A-B01 导出明细行不正确: %v", m)
			}
		}
	}
	if sum != 90 {
		t.Errorf("A-B01 明细有效分钟合计应为 90（s03 待认定 0 + stu2 90），实际 %d", sum)
	}
	// 学生可见完整历史
	hist := recAfter["history"].([]any)
	if len(hist) < 7 {
		t.Errorf("记录历史应包含提交/退回/补充/核实/通过/更正等，实际 %d 条: %v", len(hist), hist)
	}
}

// ---- 用例：数据组 C 批量认定、异常隔离、导出一致与公式注入 ----

func TestBatchDecisionsAndReports(t *testing.T) {
	e := newTestEnv(t)
	host, audit, c01, s01 := e.login("host"), e.login("audit"), e.login("c01"), e.login("s01")

	as := e.state(audit)
	cReady := []map[string]any{}
	cExc := []map[string]any{}
	for _, r := range recordsOf(as, "A-C01") {
		if str(r["status"]) == "ready" {
			cReady = append(cReady, r)
		} else {
			cExc = append(cExc, r)
		}
	}
	if len(cReady) != 27 || len(cExc) != 3 {
		t.Fatalf("组 C 初始应为 27 ready + 3 exception，实际 %d/%d", len(cReady), len(cExc))
	}
	// 构造一条“已核实待审”记录（s03 的 A-B01 正常记录），用于验证批量只收正常件
	hostState := e.state(host)
	bReady := recordOfStudent(t, hostState, "A-B01", "U-S03")
	vStart, vEnd := e.iso(e.dayAt(-1, 14, 0)), e.iso(e.dayAt(-1, 15, 30))
	ver := e.ok(http.MethodPost, "/records/"+str(bReady["id"])+"/case", host, map[string]any{"action": "verify", "start_at": vStart, "end_at": vEnd, "note": "分组表显示完成全部区域", "version": num(bReady["version"])})
	verifiedID, verifiedVer := str(bReady["id"]), num(ver["version"])

	// 1) 混批（正常 + 异常）整体拒绝，预览同样拒绝
	items := []map[string]any{}
	for _, r := range cReady {
		items = append(items, map[string]any{"id": r["id"], "version": num(r["version"])})
	}
	mixed := append(append([]map[string]any{}, items...), map[string]any{"id": cExc[0]["id"], "version": num(cExc[0]["version"])})
	r := e.req(http.MethodPost, "/decisions/preview", audit, map[string]any{"items": mixed, "action": "approve"})
	if r.Status != 409 || str(r.Body["code"]) != "BATCH_EXCEPTION" || len(r.Body["conflicts"].([]any)) != 1 {
		t.Errorf("混批预览应 409 BATCH_EXCEPTION 并指认异常行: %d %v", r.Status, r.Body)
	}
	e.fail(http.MethodPost, "/decisions", audit, map[string]any{"items": mixed, "action": "approve"}, 409, "BATCH_EXCEPTION")
	// 正常 + 已核实待审 也属于非正常件，不能混批
	mixed2 := append(append([]map[string]any{}, items...), map[string]any{"id": verifiedID, "version": verifiedVer})
	e.fail(http.MethodPost, "/decisions", audit, map[string]any{"items": mixed2, "action": "approve"}, 409, "BATCH_EXCEPTION")
	// 整体不写：仍 27 条 ready
	if n := e.count(`SELECT count(*) FROM records WHERE activity_id='A-C01' AND status='ready'`); n != 27 {
		t.Fatalf("混批拒绝后组 C 应仍为 27 条 ready，实际 %d", n)
	}

	// 2) 版本过期整批不写，并返回冲突行
	stale := append([]map[string]any{}, items...)
	stale[3] = map[string]any{"id": cReady[3]["id"], "version": num(cReady[3]["version"]) + 2}
	st := e.fail(http.MethodPost, "/decisions", audit, map[string]any{"items": stale, "action": "approve"}, 409, "STALE_VERSION")
	cf := st["conflicts"].([]any)
	if len(cf) != 1 || str(cf[0].(map[string]any)["id"]) != str(cReady[3]["id"]) || num(cf[0].(map[string]any)["current_version"]) != num(cReady[3]["version"]) {
		t.Errorf("版本冲突应指出具体行: %v", cf)
	}
	if n := e.count(`SELECT count(*) FROM records WHERE activity_id='A-C01' AND status='ready'`); n != 27 {
		t.Errorf("版本冲突后不应有半批写入，实际 ready=%d", n)
	}
	// 3) 字段校验
	e.fail(http.MethodPost, "/decisions", audit, map[string]any{"items": []map[string]any{}, "action": "approve"}, 422, "VALIDATION_ERROR")
	e.fail(http.MethodPost, "/decisions", audit, map[string]any{"items": []map[string]any{items[0], items[0]}, "action": "approve"}, 422, "VALIDATION_ERROR")
	e.fail(http.MethodPost, "/decisions", audit, map[string]any{"items": items, "action": "reject", "reason": ""}, 422, "VALIDATION_ERROR")
	e.fail(http.MethodPost, "/decisions", audit, map[string]any{"items": items, "action": "unknown"}, 422, "VALIDATION_ERROR")
	e.fail(http.MethodPost, "/decisions", audit, map[string]any{"items": []map[string]any{{"id": "R-NOPE", "version": 1}}, "action": "approve"}, 404, "NOT_FOUND")

	// 4) 批量通过 27 条正常记录：总计 3240 分钟，异常 3 条仍在，授分 0 人
	pv := e.ok(http.MethodPost, "/decisions/preview", audit, map[string]any{"items": items, "action": "approve", "reason": "批量认定"})
	if num(pv["before"]) != 0 || num(pv["after"]) != 3240 {
		t.Fatalf("批量预览应为 0→3240: %v", pv["before"])
	}
	if len(pv["students"].([]any)) != 27 {
		t.Errorf("批量预览应涉及 27 名学生: %d", len(pv["students"].([]any)))
	}
	dec := e.ok(http.MethodPost, "/decisions", audit, map[string]any{"items": items, "action": "approve", "reason": "批量认定"})
	if num(dec["before"]) != 0 || num(dec["after"]) != 3240 || len(dec["items"].([]any)) != 27 || len(dec["decision_ids"].([]any)) != 27 {
		t.Fatalf("批量认定响应不正确: before=%v after=%v items=%d", dec["before"], dec["after"], len(dec["items"].([]any)))
	}
	as = e.state(audit)
	statusCount := map[string]int{}
	for _, r := range recordsOf(as, "A-C01") {
		statusCount[str(r["status"])]++
	}
	if statusCount["approved"] != 27 || statusCount["exception"] != 3 {
		t.Errorf("批量认定后组 C 应为 27 approved + 3 exception，实际 %v", statusCount)
	}
	granted := 0
	for _, s := range as["students"].([]any) {
		m := s.(map[string]any)
		if str(m["credit"]) == "granted" {
			granted++
		}
	}
	if granted != 0 {
		t.Errorf("组 C 每人 120 分钟未达 480，授分应为 0 人，实际 %d", granted)
	}
	// 5) 已核实待审的异常件可单独通过（9 分钟转入 s03）
	xpv := e.ok(http.MethodPost, "/decisions/preview", audit, map[string]any{"items": []map[string]any{{"id": verifiedID, "version": verifiedVer}}, "action": "approve"})
	if num(xpv["before"]) != 120 || num(xpv["after"]) != 210 {
		t.Errorf("单条已核实记录预览应为 120→210（14:00–15:30 共 90 分钟）: %v", xpv)
	}
	single := e.ok(http.MethodPost, "/decisions", audit, map[string]any{"items": []map[string]any{{"id": verifiedID, "version": verifiedVer}}, "action": "approve", "reason": "核实通过"})
	if num(single["after"]) != 210 {
		t.Errorf("单条通过后 s03 应为 210: %v", single["after"])
	}

	// 6) 对账：个人有效分钟之和 == 活动明细当前版本分钟之和 == 学期汇总合计
	as = e.state(audit)
	stuSum, recSum := 0, 0
	for _, s := range as["students"].([]any) {
		stuSum += num(s.(map[string]any)["minutes"])
	}
	for _, r := range as["records"].([]any) {
		recSum += num(r.(map[string]any)["minutes"])
	}
	if stuSum != recSum || stuSum != 717+3240+90 {
		t.Fatalf("对账不一致：学生合计=%d 记录合计=%d 期望=%d", stuSum, recSum, 717+3240+9)
	}
	termsJSON := e.ok(http.MethodGet, "/reports/terms?format=json", audit, nil)
	termsSum := 0
	for _, r := range termsJSON["rows"].([]any) {
		termsSum += num(r.(map[string]any)["minutes_total"])
	}
	if termsSum != stuSum {
		t.Fatalf("学期汇总合计 %d 应等于个人分钟之和 %d", termsSum, stuSum)
	}
	actsJSON := e.ok(http.MethodGet, "/reports/activities?format=json", audit, nil)
	if num(actsJSON["total"]) != 44 {
		t.Errorf("活动明细应覆盖全部 44 条记录，实际 %v", actsJSON["total"])
	}
	actsSum := 0
	for _, r := range actsJSON["rows"].([]any) {
		actsSum += num(r.(map[string]any)["minutes"])
	}
	if actsSum != stuSum {
		t.Fatalf("活动明细合计 %d 应等于个人分钟之和 %d", actsSum, stuSum)
	}
	// 同筛选（班级）下汇总与明细一致；跨院数据不混入
	cls := url.QueryEscape("25电商1班")
	fTerms := e.ok(http.MethodGet, "/reports/terms?format=json&class_name="+cls, audit, nil)
	if len(fTerms["rows"].([]any)) != 1 || num(fTerms["rows"].([]any)[0].(map[string]any)["minutes_total"]) != 3240 {
		t.Errorf("班级筛选汇总不正确: %v", fTerms["rows"])
	}
	fActs := e.ok(http.MethodGet, "/reports/activities?format=json&class_name="+cls, audit, nil)
	s := 0
	for _, r := range fActs["rows"].([]any) {
		m := r.(map[string]any)
		if str(m["class_name"]) != "25电商1班" {
			t.Errorf("班级筛选混入其他班级: %v", m)
		}
		s += num(m["minutes"])
	}
	if num(fActs["total"]) != 32 || s != 3240 {
		t.Errorf("班级筛选明细应为 32 行（A-C01 30 行 + A-108 与新建活动的未开始记录 2 行）/ 3240 分钟: total=%v sum=%d", fActs["total"], s)
	}
	// 活动筛选只作用于活动口径
	fAct := e.ok(http.MethodGet, "/reports/activities?format=json&activity_id=A-C01", audit, nil)
	if num(fAct["total"]) != 30 {
		t.Errorf("活动筛选 A-C01 应为 30 行: %v", fAct["total"])
	}
	// 机电学院活动不在本院导出内
	if n := e.count(`SELECT count(*) FROM records WHERE activity_id='A-D01' AND term_id=(SELECT id FROM terms WHERE rule_version='DEMO-1' ORDER BY start_date DESC LIMIT 1)`); n != 3 {
		t.Fatalf("种子中应有 3 条机电学院记录，实际 %d", n)
	}
	for _, r := range actsJSON["rows"].([]any) {
		m := r.(map[string]any)
		if str(m["class_name"]) == "24机电1班" || str(m["activity_id"]) == "A-D01" {
			t.Errorf("审核人导出混入其他学院数据: %v", m)
		}
	}

	// 7) 导出 CSV：UTF-8 BOM、表头、批次号、行数与内容
	rCSV := e.req(http.MethodGet, "/reports/terms", audit, nil)
	if rCSV.Status != 200 || !strings.Contains(rCSV.Header.Get("Content-Type"), "text/csv") || !strings.Contains(rCSV.Header.Get("Content-Disposition"), "attachment") {
		t.Fatalf("学期汇总 CSV 响应头不正确: %d %v", rCSV.Status, rCSV.Header)
	}
	rows := parseCSV(t, rCSV.Raw)
	batch := rCSV.Header.Get("X-Export-Batch")
	if batch == "" || rCSV.Header.Get("X-Export-Rows") != "4" || len(rows) != 5 {
		t.Fatalf("学期汇总 CSV 行数或批次不正确: header=%v rows=%d", rCSV.Header, len(rows))
	}
	hdr := rows[0]
	for _, col := range []string{"导出批次", "导出时间", "演示标志", "学期", "规则版本", "学院", "班级", "应统计人数", "已达标人数", "已授分人数", "待复核人数", "有效分钟合计", "达标率"} {
		colIndex(t, hdr, col)
	}
	iClass, iRoster, iReached, iGranted, iPending, iMinutes, iRate, iBatch, iRule, iDemo := colIndex(t, hdr, "班级"), colIndex(t, hdr, "应统计人数"),
		colIndex(t, hdr, "已达标人数"), colIndex(t, hdr, "已授分人数"), colIndex(t, hdr, "待复核人数"), colIndex(t, hdr, "有效分钟合计"), colIndex(t, hdr, "达标率"),
		colIndex(t, hdr, "导出批次"), colIndex(t, hdr, "规则版本"), colIndex(t, hdr, "演示标志")
	seen := map[string][]string{}
	for _, row := range rows[1:] {
		if row[iBatch] != batch {
			t.Errorf("CSV 行批次不一致: %s vs %s", row[iBatch], batch)
		}
		if row[iRule] != "DEMO-1" || !strings.Contains(row[iDemo], "模拟") {
			t.Errorf("CSV 应带规则版与模拟标志: %v", row)
		}
		seen[row[iClass]] = row
	}
	if r := seen["25电商1班"]; r[iRoster] != "30" || r[iReached] != "0" || r[iGranted] != "0" || r[iPending] != "0" || r[iMinutes] != "3240" || r[iRate] != "0.0%" {
		t.Errorf("25电商1班 CSV 行不正确: %v", r)
	}
	if r := seen["24工商1班"]; r[iRoster] != "0" || r[iRate] != "—" || r[iMinutes] != "0" {
		t.Errorf("空班 CSV 行应为 0 人 / — / 0: %v", r)
	}
	if r := seen["24会计1班"]; r[iRoster] != "6" || r[iReached] != "0" || r[iGranted] != "0" || r[iMinutes] != "807" {
		t.Errorf("24会计1班 CSV 行应为 6 人 / 807 分钟（222+375+210）: %v", r)
	}
	// 班级筛选导出
	rCls := e.req(http.MethodGet, "/reports/terms?class_name="+cls, audit, nil)
	if rows := parseCSV(t, rCls.Raw); len(rows) != 2 {
		t.Errorf("班级筛选 CSVT 应只有表头+1 行，实际 %d 行", len(rows))
	}

	// 8) 公式样式文本：活动名/任务/地点以 = + - @ 开头时导出须转义，不执行公式
	fb := e.activityBody("=SUM(A1:A2)", 5)
	fb["task"] = "+1+1"
	fb["place"] = "-2+3"
	fb["notes"] = "@cmd"
	fid, _ := e.createActivity(host, fb)
	if a := findActivity(t, e.state(host), fid); str(a["title"]) != "=SUM(A1:A2)" {
		t.Errorf("界面数据不应被转义改写: %v", a["title"])
	}
	e.enrollApproved(fid, c01, e.login(testDefaultLeader))
	rActCSV := e.req(http.MethodGet, "/reports/activities?activity_id="+fid, audit, nil)
	if rActCSV.Status != 200 {
		t.Fatalf("活动明细 CSV 失败: %d", rActCSV.Status)
	}
	aRows := parseCSV(t, rActCSV.Raw)
	aHdr := aRows[0]
	for _, col := range []string{"活动编号", "活动名称", "学生模拟编号", "记录编号", "当前版本", "时间来源", "有效分钟", "状态码", "记录状态", "导出批次", "演示标志", "规则版本"} {
		colIndex(t, aHdr, col)
	}
	if len(aRows) != 2 {
		t.Fatalf("新活动明细应 1 行数据: %d", len(aRows))
	}
	actName := aRows[1][colIndex(t, aHdr, "活动名称")]
	if actName != "'=SUM(A1:A2)" {
		t.Errorf("以 = 开头的活动名导出应前置单引号，实际 %q", actName)
	}
	if sid := aRows[1][colIndex(t, aHdr, "学生模拟编号")]; sid != "U-C01" {
		t.Errorf("明细应以模拟编号标识学生，实际 %q", sid)
	}
	// 明细不得包含申请全文或凭据字段
	for _, col := range aHdr {
		for _, forbidden := range []string{"说明", "依据", "凭据", "evidence", "case_note"} {
			if col == forbidden {
				t.Errorf("活动明细不应包含字段 %s", col)
			}
		}
	}
	// 全量活动明细 CSV 与 JSON 行数一致
	rAllCSV := e.req(http.MethodGet, "/reports/activities", audit, nil)
	allRows := parseCSV(t, rAllCSV.Raw)
	if len(allRows)-1 != 45 { // 44 条种子/已审记录 + 新建活动 1 条
		t.Errorf("活动明细 CSV 应有 45 行数据，实际 %d", len(allRows)-1)
	}
	if rAllCSV.Header.Get("X-Export-Rows") != "45" {
		t.Errorf("X-Export-Rows 应为 45: %s", rAllCSV.Header.Get("X-Export-Rows"))
	}
	// 核验方式可能在签到与签退之间变更。两份导出均须按原始事件回读。
	wantSource := map[string]string{"A-H03": "现场码签到、扫码签退", "A-H05": "扫码签到、现场码签退"}
	gotJSON, gotCSV := map[string]string{}, map[string]string{}
	for _, raw := range actsJSON["rows"].([]any) {
		item := raw.(map[string]any)
		gotJSON[str(item["activity_id"])] = str(item["time_source"])
	}
	for _, item := range allRows[1:] {
		gotCSV[item[colIndex(t, allRows[0], "活动编号")]] = item[colIndex(t, allRows[0], "时间来源")]
	}
	for id, want := range wantSource {
		if gotJSON[id] != want || gotCSV[id] != want {
			t.Errorf("核验方式 %s 应为 %s，JSON=%s CSV=%s", id, want, gotJSON[id], gotCSV[id])
		}
	}
	// 9) 导出审计：记录操作人、筛选项、时间与行数
	if n := e.count(`SELECT count(*) FROM audit_logs WHERE action='export_terms' AND actor_id='U-AUDIT' AND detail->>'export_batch'=$1 AND (detail->>'rows')::int=4`, batch); n != 1 {
		t.Errorf("导出日志应记录操作人/批次/行数，实际 %d", n)
	}
	if n := e.count(`SELECT count(*) FROM audit_logs WHERE action='export_activities' AND actor_id='U-AUDIT'`); n < 3 {
		t.Errorf("活动明细导出日志应至少 3 条，实际 %d", n)
	}
	// 10) 导出权限：带队人/学生禁止；其他学院审核人不存在；审核人只能导出本院
	e.fail(http.MethodGet, "/reports/terms", host, nil, 403, "FORBIDDEN")
	e.fail(http.MethodGet, "/reports/activities", host, nil, 403, "FORBIDDEN")
	e.fail(http.MethodGet, "/reports/terms", s01, nil, 403, "FORBIDDEN")
	e.fail(http.MethodGet, "/reports/activities", c01, nil, 403, "FORBIDDEN")
	e.fail(http.MethodGet, "/reports/terms?format=xml", audit, nil, 422, "VALIDATION_ERROR")
	_ = s01
}

// ---- 用例：授分规则（阻断、竞争、重新确认、撤销后再授）----

// bFlowToEligible 通过业务接口把 stu2 从 375 推进到 480（达标待认定）。
func bFlowToEligible(e *testEnv) (recID string) {
	e.t.Helper()
	host, audit, stu2 := e.login("host"), e.login("audit"), e.login("stu2")
	rec := recordOfStudent(e.t, e.state(stu2), "A-B01", "U-STU2")
	recID = str(rec["id"])
	v14, v1545 := e.iso(e.dayAt(-1, 14, 0)), e.iso(e.dayAt(-1, 15, 45))
	e.ok(http.MethodPost, "/records/"+recID+"/case", stu2, map[string]any{"action": "submit", "start_at": v14, "end_at": v1545, "note": "结束时手机没电，15:45 交还工具后离开，请核对", "evidence_images": []string{"/api/v1/uploads/evidence/EVI-test-02.jpg"}, "version": num(rec["version"])})
	hRec := findRecord(e.t, e.state(host), recID)
	e.ok(http.MethodPost, "/records/"+recID+"/case", host, map[string]any{"action": "verify", "start_at": v14, "end_at": v1545, "note": "工具归还单显示 15:45 交还，现场见证", "version": num(hRec["version"])})
	aRec := findRecord(e.t, e.state(audit), recID)
	e.ok(http.MethodPost, "/decisions", audit, map[string]any{"items": []map[string]any{{"id": recID, "version": num(aRec["version"])}}, "action": "approve", "reason": "核实通过"})
	return recID
}

func TestCreditRulesAndConcurrency(t *testing.T) {
	e := newTestEnv(t)
	host, audit, stu2, stu1 := e.login("host"), e.login("audit"), e.login("stu2"), e.login("stu1")

	// 1) 未达标不能授分；当前无学分可撤销
	st1 := findStudent(t, e.state(stu2), "U-STU2")
	e.fail(http.MethodPost, "/credits", audit, map[string]any{"student_id": "U-STU2", "version": num(st1["version"]), "action": "grant", "reason": "未达标"}, 409, "NOT_ELIGIBLE")
	e.fail(http.MethodPost, "/credits", audit, map[string]any{"student_id": "U-STU2", "version": num(st1["version"]), "action": "revoke", "reason": "无学分"}, 409, "INVALID_STATE")
	e.fail(http.MethodPost, "/credits", host, map[string]any{"student_id": "U-STU2", "version": num(st1["version"]), "action": "grant", "reason": "带队人无权授分"}, 403, "FORBIDDEN")
	e.fail(http.MethodPost, "/credits", stu2, map[string]any{"student_id": "U-STU2", "version": num(st1["version"]), "action": "grant", "reason": "学生不能自己授分"}, 403, "FORBIDDEN")
	e.fail(http.MethodPost, "/credits", audit, map[string]any{"student_id": "U-D01", "version": 1, "action": "grant", "reason": "跨院学生"}, 404, "NOT_FOUND")
	e.fail(http.MethodPost, "/credits", audit, map[string]any{"student_id": "U-STU2", "version": num(st1["version"]), "action": "revoke"}, 422, "VALIDATION_ERROR")
	e.fail(http.MethodPost, "/credits", audit, map[string]any{"student_id": "U-STU2", "action": "grant", "reason": "缺少版本"}, 422, "VALIDATION_ERROR")

	// 2) 未处理异常（数据组 C 中 c01 已认定 120 但无异常；为 stu2 构造一条未处理异常记录）
	//    通过正常流程：创建活动 → 报名 → 开场 → 逾窗自动结场（无考勤）
	now := e.now().Truncate(time.Second)
	bid, bv := e.createActivity(host, e.activityBody("阻断授分的未处理异常", 5))
	e.enrollApproved(bid, stu2, e.login(testDefaultLeader))
	e.exec(`UPDATE activities SET start_at=$2, deadline=$2, end_at=$3 WHERE id=$1`, bid, now.Add(-30*time.Minute), now.Add(20*time.Minute))
	r := e.ok(http.MethodPost, "/activities/"+bid+"/actions", host, map[string]any{"action": "open", "version": bv})
	_ = r
	e.exec(`UPDATE activities SET end_at=$2 WHERE id=$1`, bid, now.Add(-20*time.Minute))
	blocker := recordOfStudent(t, e.state(stu2), bid, "U-STU2")
	if str(blocker["status"]) != "exception" {
		t.Fatalf("应为未处理异常记录: %v", blocker)
	}

	// 3) 走完 B 流程到 480 分钟（仍存在未处理异常 → 暂停授分）
	bFlowToEligible(e)
	st2 := findStudent(t, e.state(stu2), "U-STU2")
	if num(st2["minutes"]) != 480 || str(st2["credit"]) != "eligible" {
		t.Fatalf("应为 480/eligible: %v", st2)
	}
	blk := e.fail(http.MethodPost, "/credits", audit, map[string]any{"student_id": "U-STU2", "version": num(st2["version"]), "action": "grant", "reason": "尝试在异常未处理时授分"}, 409, "CREDIT_BLOCKED")
	brs := blk["blocking_records"].([]any)
	if len(brs) != 1 || str(brs[0].(map[string]any)["id"]) != str(blocker["id"]) {
		t.Errorf("阻断授分应指明未处理记录: %v", brs)
	}
	// 正常未认定的 ready 记录不阻断：c01 有一条已通过的 C01 之外的...（略，见下）
	// 审核人将异常记录结案为不予认定（须理由）
	e.fail(http.MethodPost, "/decisions", audit, map[string]any{"items": []map[string]any{{"id": blocker["id"], "version": num(blocker["version"])}}, "action": "reject", "reason": ""}, 422, "VALIDATION_ERROR")
	e.ok(http.MethodPost, "/decisions", audit, map[string]any{"items": []map[string]any{{"id": blocker["id"], "version": num(blocker["version"])}}, "action": "reject", "reason": "无考勤也无核实依据，不予认定"})
	// 4) 授分后：撤销
	g := e.ok(http.MethodPost, "/credits", audit, map[string]any{"student_id": "U-STU2", "version": num(st2["version"]), "action": "grant", "reason": "达标认定"})
	if g["credit"] != "granted" || num(g["credit_hundredths"]) != 50 {
		t.Fatalf("授分失败: %v", g)
	}
	rv := e.ok(http.MethodPost, "/credits", audit, map[string]any{"student_id": "U-STU2", "version": num(g["version"]), "action": "revoke", "reason": "人工复核撤销测试"})
	if rv["credit"] != "revoked" {
		t.Fatalf("撤销失败: %v", rv)
	}
	// 5) 撤销后再次达标允许重新申请：两个并发授分请求只成功一个，另一个版本过期
	ver := num(rv["version"])
	var wg sync.WaitGroup
	results := make([]hresp, 2)
	startCh := make(chan struct{})
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-startCh
			results[i] = e.req(http.MethodPost, "/credits", audit, map[string]any{"student_id": "U-STU2", "version": ver, "action": "grant", "reason": "撤销后重新认定"})
		}(i)
	}
	close(startCh)
	wg.Wait()
	okN, staleN := 0, 0
	var newVer int
	for _, rr := range results {
		switch rr.Status {
		case 200:
			okN++
			if rr.Body["credit"] != "granted" {
				t.Errorf("重新授分结果应为 granted: %v", rr.Body)
			}
			newVer = num(rr.Body["version"])
		case 409:
			if str(rr.Body["code"]) != "STALE_VERSION" {
				t.Errorf("并发授分失败方应为 STALE_VERSION: %v", rr.Body)
			}
			staleN++
		default:
			t.Errorf("并发授分出现非预期响应: %d %s", rr.Status, string(rr.Raw))
		}
	}
	if okN != 1 || staleN != 1 {
		t.Fatalf("并发授分应恰好 1 成功 1 版本过期，实际 %d/%d", okN, staleN)
	}
	if n := e.count(`SELECT count(*) FROM credit_decisions WHERE student_id='U-STU2' AND action='grant'`); n != 2 {
		t.Errorf("授分决定应为 2 条（首次 + 重新认定），实际 %d", n)
	}
	// 6) 审核竞争：更正与授分并发 —— 绝不能留下基于过期分钟的有效学分
	recID := str(recordOfStudent(t, e.state(stu2), "A-B01", "U-STU2")["id"])
	hRec := findRecord(t, e.state(host), recID)
	e.ok(http.MethodPost, "/records/"+recID+"/case", host, map[string]any{"action": "verify", "start_at": e.iso(e.dayAt(-1, 14, 0)), "end_at": e.iso(e.dayAt(-1, 15, 30)), "note": "复核交接单，实际交还 15:30", "version": num(hRec["version"])})
	aRec := findRecord(t, e.state(audit), recID)
	st2 = findStudent(t, e.state(stu2), "U-STU2")
	// 旧版决定：若在更正前提交授分（已授分则幂等返回），若在更正后提交则版本过期；
	// 再用新版本补发一次授分请求，确保无论如何都尝试“用过期依据授分”。
	ch := make(chan struct{})
	var rDec, rCred, rCredLate hresp
	var raceWG sync.WaitGroup
	raceWG.Add(2)
	go func() {
		defer raceWG.Done()
		<-ch
		rDec = e.req(http.MethodPost, "/decisions", audit, map[string]any{"items": []map[string]any{{"id": recID, "version": num(aRec["version"])}}, "action": "approve", "reason": "更正为 15:30"})
	}()
	go func() {
		defer raceWG.Done()
		<-ch
		rCred = e.req(http.MethodPost, "/credits", audit, map[string]any{"student_id": "U-STU2", "version": num(st2["version"]), "action": "grant", "reason": "与更正并发的授分"})
	}()
	close(ch)
	raceWG.Wait()
	if rDec.Status != 200 {
		t.Fatalf("更正决定失败: %d %s", rDec.Status, string(rDec.Raw))
	}
	if rCred.Status != 200 && !(rCred.Status == 409 && str(rCred.Body["code"]) == "STALE_VERSION") {
		t.Fatalf("并发授分应为 200 或 STALE_VERSION: %d %s", rCred.Status, string(rCred.Raw))
	}
	// 模拟前端用旧版本再点一次授分（必然过期），再用新版本点一次
	st2 = findStudent(t, e.state(stu2), "U-STU2")
	rCredLate = e.req(http.MethodPost, "/credits", audit, map[string]any{"student_id": "U-STU2", "version": newVer, "action": "grant", "reason": "过期版本再授分"})
	if rCredLate.Status == 200 {
		t.Fatalf("用过期版本授分不应成功: %s", string(rCredLate.Raw))
	}
	// 关键断言：最终 465 分钟且学分待复核，有效学分暂不统计
	st2 = findStudent(t, e.state(stu2), "U-STU2")
	if num(st2["minutes"]) != 465 || str(st2["credit"]) != "pending" {
		t.Fatalf("并发更正与授分后必须为 465/pending，实际 %v", st2)
	}
	if n := e.count(`SELECT credit_hundredths FROM students_term WHERE student_id='U-STU2' AND term_id=(SELECT id FROM terms WHERE rule_version='DEMO-1' ORDER BY start_date DESC LIMIT 1)`); n != 0 {
		t.Errorf("待复核期间有效学分应为 0，实际 %d", n)
	}
	// 7) 复核：重新核实回 15:45 → 480，待复核经审核人确认后重新授分
	hRec = findRecord(t, e.state(host), recID)
	e.ok(http.MethodPost, "/records/"+recID+"/case", host, map[string]any{"action": "verify", "start_at": e.iso(e.dayAt(-1, 14, 0)), "end_at": e.iso(e.dayAt(-1, 15, 45)), "note": "再次核对交接单与见证人，确认 15:45", "version": num(hRec["version"])})
	aRec = findRecord(t, e.state(audit), recID)
	r = e.ok(http.MethodPost, "/decisions", audit, map[string]any{"items": []map[string]any{{"id": recID, "version": num(aRec["version"])}}, "action": "approve", "reason": "复核确认 15:45"})
	if num(r["after"]) != 480 {
		t.Fatalf("复核后应为 480: %v", r["after"])
	}
	st2 = findStudent(t, e.state(stu2), "U-STU2")
	if str(st2["credit"]) != "pending" || num(st2["minutes"]) != 480 {
		t.Fatalf("复核达标后仍为待复核，需审核人确认: %v", st2)
	}
	g2 := e.ok(http.MethodPost, "/credits", audit, map[string]any{"student_id": "U-STU2", "version": num(st2["version"]), "action": "grant", "reason": "复核达标，重新确认 0.50 学分"})
	if g2["credit"] != "granted" || str(g2["state_before"]) != "pending" || num(g2["credit_hundredths"]) != 50 {
		t.Fatalf("复核确认授分响应不正确: %v", g2)
	}
	// 单学期最多 0.50：继续重复点击不再增加
	g3 := e.ok(http.MethodPost, "/credits", audit, map[string]any{"student_id": "U-STU2", "version": num(g2["version"]), "action": "grant", "reason": "重复"})
	if g3["already"] != true || num(g3["credit_hundredths"]) != 50 {
		t.Errorf("单学期最多 0.50 学分，重复授分应幂等: %v", g3)
	}
	// 最终一致性
	_ = stu1
}

func TestAttendanceSource(t *testing.T) {
	for _, tt := range []struct{ in, out, want string }{
		{"manual", "manual", "现场码"}, {"scan", "scan", "现场扫码"},
		{"manual", "scan", "现场码签到、扫码签退"}, {"scan", "manual", "扫码签到、现场码签退"},
		{"", "manual", "现场打卡"},
	} {
		if got := attendanceSource(tt.in, tt.out); got != tt.want {
			t.Errorf("%v: got %q", tt, got)
		}
	}
}
