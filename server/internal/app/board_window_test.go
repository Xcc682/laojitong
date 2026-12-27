package app

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"testing"
	"time"
)

func uploadTestCompletionPhoto(t *testing.T, e *testEnv, actID, token string) map[string]any {
	t.Helper()
	proof := e.ok(http.MethodPost, "/activities/"+actID+"/completion-proof", token, map[string]any{
		"place": "紫霄中区 · 图书馆一层大厅",
		"lat":   25.512381,
		"lng":   119.050475,
	})
	traceCode := str(proof["trace_code"])
	if traceCode == "" || str(proof["verify_url"]) == "" {
		t.Fatalf("completion-proof 应签发 trace_code 与 verify_url: %v", proof)
	}

	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, err := mw.CreateFormFile("file", "done.jpg")
	if err != nil {
		t.Fatal(err)
	}
	// Minimal valid JPEG header bytes
	_, _ = fw.Write([]byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 'J', 'F', 'I', 'F', 0x00, 0x01, 0x01, 0x00, 0x00, 0x01, 0x00, 0x01, 0x00, 0x00, 0xFF, 0xD9})
	_ = mw.WriteField("trace_code", traceCode)
	_ = mw.WriteField("place", "紫霄中区 · 图书馆一层大厅")
	_ = mw.WriteField("lat", "25.512381")
	_ = mw.WriteField("lng", "119.050475")
	_ = mw.Close()

	req, err := http.NewRequest(http.MethodPost, e.srv.URL+"/api/v1/activities/"+actID+"/completion-photo", &buf)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("upload completion photo status=%d body=%s", resp.StatusCode, string(raw))
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestStrictCheckinWindowEarlySwitchOutLedAndDashboard(t *testing.T) {
	e := newTestEnv(t)
	admin := e.login("admin")
	stu1 := e.login("stu1")
	leader := e.login("s05")

	// 1. 创建明天 10:00-12:00 的活动（只传活动介绍 task，不传 standard 也可发布），报名通过 stu1
	body := e.activityBody("严格时间窗校验活动", 5)
	body["task"] = "统一活动介绍：按时到场参与志愿整理。"
	body["standard"] = ""
	body["notes"] = ""
	body["leader_accounts"] = []string{"s05"}
	body["start_at"] = e.iso(e.dayAt(1, 10, 0))
	body["end_at"] = e.iso(e.dayAt(1, 12, 0))
	body["signup_start"] = e.iso(e.now().Add(-time.Hour))
	body["deadline"] = e.iso(e.dayAt(1, 10, 0))
	id, v := e.createActivity(admin, body)
	e.enrollApproved(id, stu1, leader)

	now := e.now().Truncate(time.Second)

	// 2. 活动开始前 5 分钟：禁止提前开启签到（OpenBeforeStart=0）
	e.app.Cfg.OpenBeforeStart = 0
	e.exec(`UPDATE activities SET start_at=$2, end_at=$3 WHERE id=$1`, id, now.Add(5*time.Minute), now.Add(65*time.Minute))
	e.fail(http.MethodPost, "/activities/"+id+"/actions", admin, map[string]any{"action": "open", "version": v}, 409, "PHASE_CHANGED")
	e.fail(http.MethodPost, "/activities/"+id+"/rounds", leader, map[string]any{}, 409, "PHASE_CHANGED")

	// 3. 到达活动时间内（已开始 5 分钟，距结束 55 分钟）：可以开启签到、下发签到码并签到
	e.exec(`UPDATE activities SET start_at=$2, end_at=$3 WHERE id=$1`, id, now.Add(-5*time.Minute), now.Add(55*time.Minute))
	openRes := e.ok(http.MethodPost, "/activities/"+id+"/actions", leader, map[string]any{"action": "open", "version": v})
	v = num(openRes["version"])
	rIn := e.ok(http.MethodPost, "/activities/"+id+"/rounds", leader, map[string]any{})
	if str(rIn["kind"]) != "in" {
		t.Fatalf("签到阶段 round kind 应为 in，实际 %v", rIn["kind"])
	}
	codeIn := str(rIn["code"])
	e.ok(http.MethodPost, "/activities/"+id+"/attendance", stu1, map[string]any{
		"kind": "in", "code": codeIn, "method": "manual",
		"lat": 25.512381, "lng": 119.050475, "accuracy": 10,
	})

	// 4. 带队人未上传完成照片前不可切换签退；上传水印完成照后允许提前切签退，切后绝不再发签到码、旧签到码失效
	e.fail(http.MethodPost, "/activities/"+id+"/actions", leader, map[string]any{"action": "switch_out", "version": v}, 409, "COMPLETION_PHOTO_REQUIRED")
	up := uploadTestCompletionPhoto(t, e, id, leader)
	photoURL := str(up["url"])
	traceCode := str(up["trace_code"])
	if photoURL == "" || traceCode == "" || str(up["photo_sha256"]) == "" {
		t.Fatalf("完成照片上传应返回 url/trace_code/photo_sha256，实际 %v", up)
	}
	v = num(up["version"])
	getResp, err := http.Get(e.srv.URL + photoURL)
	if err != nil {
		t.Fatal(err)
	}
	_ = getResp.Body.Close()
	if getResp.StatusCode != http.StatusOK {
		t.Fatalf("公开读取完成照片应返回 200，实际 %d", getResp.StatusCode)
	}
	// 公开防伪溯源核验：真实码返回 200 valid=true，伪造码返回 404 valid=false
	vResp, err := http.Get(e.srv.URL + "/api/v1/verify/" + traceCode + "?format=json")
	if err != nil {
		t.Fatal(err)
	}
	vRaw, _ := io.ReadAll(vResp.Body)
	_ = vResp.Body.Close()
	if vResp.StatusCode != http.StatusOK {
		t.Fatalf("真实溯源码核验应返回 200，实际 %d body=%s", vResp.StatusCode, string(vRaw))
	}
	var vJSON map[string]any
	_ = json.Unmarshal(vRaw, &vJSON)
	if vJSON["valid"] != true || str(vJSON["photo_sha256"]) != str(up["photo_sha256"]) {
		t.Fatalf("核验结果异常: %v", vJSON)
	}
	fakeResp, err := http.Get(e.srv.URL + "/api/v1/verify/LJT-261226-DEADBEEF?format=json")
	if err != nil {
		t.Fatal(err)
	}
	_ = fakeResp.Body.Close()
	if fakeResp.StatusCode != http.StatusNotFound {
		t.Fatalf("伪造溯源码应返回 404，实际 %d", fakeResp.StatusCode)
	}
	swRes := e.ok(http.MethodPost, "/activities/"+id+"/actions", leader, map[string]any{"action": "switch_out", "version": v})
	if str(swRes["status"]) != "out" {
		t.Fatalf("应允许提前切换签退，实际 status=%v", swRes["status"])
	}
	rOut := e.ok(http.MethodPost, "/activities/"+id+"/rounds", leader, map[string]any{})
	if str(rOut["kind"]) != "out" {
		t.Fatalf("切到签退后绝不能展示签到码，实际 kind=%v", rOut["kind"])
	}
	e.fail(http.MethodPost, "/activities/"+id+"/attendance", stu1, map[string]any{
		"kind": "in", "code": codeIn, "method": "manual",
		"lat": 25.512381, "lng": 119.050475, "accuracy": 10,
	}, 409, "PHASE_CHANGED")
	e.ok(http.MethodPost, "/activities/"+id+"/attendance", stu1, map[string]any{
		"kind": "out", "code": str(rOut["code"]), "method": "manual",
		"lat": 25.512381, "lng": 119.050475, "accuracy": 10,
	})

	// 5. 超过结束时间（end_at 已过 5 分钟）即使停留在 in 状态，也不允许生成签到码或签到
	e.exec(`UPDATE activities SET status='in', start_at=$2, end_at=$3 WHERE id=$1`, id, now.Add(-65*time.Minute), now.Add(-5*time.Minute))
	e.fail(http.MethodPost, "/activities/"+id+"/rounds", leader, map[string]any{}, 409, "PHASE_CHANGED")
	e.fail(http.MethodPost, "/activities/"+id+"/attendance", stu1, map[string]any{
		"kind": "in", "code": codeIn, "method": "manual",
		"lat": 25.512381, "lng": 119.050475, "accuracy": 10,
	}, 409, "PHASE_CHANGED")

	// 6. GET /api/v1/my-led-activities 返回该带队学生全部带队活动（含跨学期）
	led := e.ok(http.MethodGet, "/my-led-activities", leader, nil)
	ledItems, _ := led["items"].([]any)
	if len(ledItems) == 0 {
		t.Fatalf("s05 应能查到带队活动列表，实际为空: %v", led)
	}
	e.fail(http.MethodGet, "/my-led-activities", admin, nil, 403, "FORBIDDEN")

	// 6b. GET /api/v1/activities/:id/roster 返回签到/签退实时名单
	ros := e.ok(http.MethodGet, "/activities/"+id+"/roster", leader, nil)
	rosSum, _ := ros["summary"].(map[string]any)
	if rosSum == nil || num(rosSum["total"]) != 1 || num(rosSum["checked_in"]) != 1 || num(rosSum["checked_out"]) != 1 {
		t.Fatalf("签到签退名单汇总异常: %v", ros)
	}
	e.fail(http.MethodGet, "/activities/"+id+"/roster", stu1, nil, 403, "FORBIDDEN")

	// 7. GET /api/v1/reports/dashboard 返回全校与各学院统计看板
	dash := e.ok(http.MethodGet, "/reports/dashboard", admin, nil)
	ov, _ := dash["overview"].(map[string]any)
	cols, _ := dash["colleges"].([]any)
	if ov == nil || num(ov["total_students"]) <= 0 || len(cols) == 0 {
		t.Fatalf("数据看板 overview 或 colleges 异常: %v", dash)
	}
	e.fail(http.MethodGet, "/reports/dashboard", stu1, nil, 403, "FORBIDDEN")
}
