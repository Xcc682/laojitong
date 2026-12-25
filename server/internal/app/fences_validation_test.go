package app

import (
	"math"
	"net/http"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// ============================================================================
// P0C 集成测试（二）：发布/草稿围栏校验、旧 geo_* 兼容、旧记录缺快照兼容读取
// ============================================================================

func TestFencePublishValidationAndDraftRules(t *testing.T) {
	e := newTestEnv(t)
	admin := e.login("admin")
	const bLat, bLng = 25.5118, 119.04833
	lat1, lng1 := geoOffset(bLat, bLng, 30, 0)
	lat2, lng2 := geoOffset(bLat, bLng, -30, 0)
	mk := func() []map[string]any {
		return []map[string]any{fencePt("北门", lat1, lng1, 120), fencePt("南门", lat2, lng2, 200)}
	}
	publishBody := func(fs []map[string]any) map[string]any {
		return e.fenceBody("发布校验", "集合点", []string{"s01"}, fs)
	}

	// 1) 逐项非法发布：422 VALIDATION_ERROR，field 精确指向 fences / fences[i].xxx（或旧 geo_lat）。
	cases := []struct {
		name   string
		body   func() map[string]any
		field  string
		substr string
	}{
		{"零处围栏", func() map[string]any { return publishBody([]map[string]any{}) }, "fences", "至少"},
		{"围栏为 null", func() map[string]any { b := publishBody(nil); b["fences"] = nil; return b }, "fences", "至少"},
		{"未传 fences 且无旧坐标（兼容旧字段 geo_lat）", func() map[string]any { b := publishBody(nil); delete(b, "fences"); return b }, "geo_lat", "经度"},
		{"第1处名称超 30 字", func() map[string]any {
			fs := mk()
			fs[0]["name"] = strings.Repeat("界", 31)
			return publishBody(fs)
		}, "fences[0].name", "30"},
		{"第1处名称恰好 30 字允许（不是错误，另测）", nil, "", ""},
		{"第1处缺纬度", func() map[string]any {
			fs := mk()
			delete(fs[0], "lat")
			return publishBody(fs)
		}, "fences[0].lat", "纬度"},
		{"第1处纬度 91", func() map[string]any { fs := mk(); fs[0]["lat"] = 91; return publishBody(fs) }, "fences[0].lat", "纬度"},
		{"第1处纬度 -90.1", func() map[string]any { fs := mk(); fs[0]["lat"] = -90.1; return publishBody(fs) }, "fences[0].lat", "纬度"},
		{"第1处缺经度", func() map[string]any {
			fs := mk()
			delete(fs[0], "lng")
			return publishBody(fs)
		}, "fences[0].lng", "经度"},
		{"第1处经度 181", func() map[string]any { fs := mk(); fs[0]["lng"] = 181; return publishBody(fs) }, "fences[0].lng", "经度"},
		{"第1处经度 -180.5", func() map[string]any { fs := mk(); fs[0]["lng"] = -180.5; return publishBody(fs) }, "fences[0].lng", "经度"},
		{"第1处坐标 0,0", func() map[string]any { fs := mk(); fs[0]["lat"], fs[0]["lng"] = 0, 0; return publishBody(fs) }, "fences[0].lat", "0,0"},
		{"第1处缺半径", func() map[string]any {
			fs := mk()
			delete(fs[0], "radius_m")
			return publishBody(fs)
		}, "fences[0].radius_m", "半径"},
		{"第1处半径 20", func() map[string]any { fs := mk(); fs[0]["radius_m"] = 20; return publishBody(fs) }, "fences[0].radius_m", "30"},
		{"第1处半径 501", func() map[string]any { fs := mk(); fs[0]["radius_m"] = 501; return publishBody(fs) }, "fences[0].radius_m", "500"},
		{"第1处半径非整数", func() map[string]any { fs := mk(); fs[0]["radius_m"] = 150.5; return publishBody(fs) }, "fences[0].radius_m", "整数"},
		{"第2处半径 501 精确定位到项", func() map[string]any { fs := mk(); fs[1]["radius_m"] = 501; return publishBody(fs) }, "fences[1].radius_m", "500"},
		{"重复名称", func() map[string]any { fs := mk(); fs[1]["name"] = "北门"; return publishBody(fs) }, "fences[1].name", "重复"},
		{"重复名称忽略大小写", func() map[string]any {
			fs := mk()
			fs[0]["name"] = "Gate"
			fs[1]["name"] = "gate"
			return publishBody(fs)
		}, "fences[1].name", "重复"},
		{"重复坐标", func() map[string]any { fs := mk(); fs[1]["lat"], fs[1]["lng"] = lat1, lng1; return publishBody(fs) }, "fences[1].lat", "重复"},
	}
	for _, tc := range cases {
		if tc.name == "第1处名称恰好 30 字允许（不是错误，另测）" {
			continue
		}
		body := tc.body()
		r := e.req(http.MethodPost, "/activities", admin, body)
		if r.Status != 422 || str(r.Body["code"]) != "VALIDATION_ERROR" || str(r.Body["field"]) != tc.field {
			t.Errorf("%s: 期望 422 field=%s，实际 %d field=%v msg=%v body=%s", tc.name, tc.field, r.Status, r.Body["field"], r.Body["message"], string(r.Raw))
			continue
		}
		if msg := str(r.Body["message"]); msg == "" || !strings.Contains(msg, tc.substr) {
			t.Errorf("%s: 中文提示应包含 %q，实际 %q", tc.name, tc.substr, msg)
		}
	}
	if n := p0bCount(e, `SELECT count(*) FROM activities WHERE title=$1`, "发布校验"); n != 0 {
		t.Fatalf("非法围栏发布不应留下半成品活动，实际 %d", n)
	}
	// 名称留空或缺失时自动命名为「签到点 N」，并验证 /activities/:id/fences 按需返回坐标而 /state 不泄露。
	autoFs := []map[string]any{fencePt("", lat1, lng1, 120), {"lat": lat2, "lng": lng2, "radius_m": 200}}
	autoBody := e.fenceBody("自动命名测试", "集合点", []string{"s02"}, autoFs)
	autoBody["start_at"] = FormatTime(e.now().Add(48*time.Hour), e.loc)
	autoBody["end_at"] = FormatTime(e.now().Add(50*time.Hour), e.loc)
	autoBody["deadline"] = FormatTime(e.now().Add(47*time.Hour), e.loc)
	ra := e.req(http.MethodPost, "/activities", admin, autoBody)
	if ra.Status != 200 {
		t.Fatalf("留空围栏名称应允许发布并自动命名，实际 %d %s", ra.Status, string(ra.Raw))
	}
	autoAct := ra.Body["activity"].(map[string]any)
	gotFs := autoAct["fences"].([]any)
	if str(gotFs[0].(map[string]any)["name"]) != "签到点 1" || str(gotFs[1].(map[string]any)["name"]) != "签到点 2" {
		t.Fatalf("自动命名结果不正确: %v", gotFs)
	}
	stu := e.login("stu1")
	rf := e.req(http.MethodGet, "/activities/"+str(autoAct["id"])+"/fences", stu, nil)
	if rf.Status != 200 {
		t.Fatalf("同院学生应可按需获取签到范围地图接口，实际 %d %s", rf.Status, string(rf.Raw))
	}
	mapFs := rf.Body["fences"].([]any)
	if len(mapFs) != 2 || mapFs[0].(map[string]any)["lat"] == nil || mapFs[0].(map[string]any)["lng"] == nil {
		t.Fatalf("签到范围地图接口应返回坐标与半径: %v", mapFs)
	}
	// 名称恰好 30 字与半径边界值 30/500 允许发布。
	okFences := []map[string]any{
		fencePt(strings.Repeat("界", 30), lat1, lng1, 30),
		fencePt("边界半径最大", lat2, lng2, 500),
	}
	okBody := publishBody(okFences)
	okBody["title"] = "发布校验边界通过"
	if len([]rune(strings.Repeat("界", 30))) != 30 || utf8.RuneCountInString(strings.Repeat("界", 30)) != 30 {
		t.Fatal("测试数据构造错误")
	}
	okr := e.ok(http.MethodPost, "/activities", admin, okBody)
	if str(okr["id"]) == "" {
		t.Fatal("合法围栏发布应成功")
	}

	// 2) 草稿 0 处围栏：保存允许；actions publish 与 PATCH publish 均 422 field=fences，草稿保持不变。
	dBody := e.fenceBody("空围栏草稿发布", "集合点", []string{"s02"}, []map[string]any{})
	dBody["publish"] = false
	dr := e.ok(http.MethodPost, "/activities", admin, dBody)
	did, dv := str(dr["id"]), num(dr["version"])
	er := e.fail(http.MethodPost, "/activities/"+did+"/actions", admin, map[string]any{"action": "publish", "version": dv}, 422, "VALIDATION_ERROR")
	if str(er["field"]) != "fences" || !strings.Contains(str(er["message"]), "至少") {
		t.Fatalf("0 处围栏 actions publish 应报 field=fences，实际 %v", er)
	}
	er = e.fail(http.MethodPatch, "/activities/"+did, admin, map[string]any{"publish": true, "version": dv}, 422, "VALIDATION_ERROR")
	if str(er["field"]) != "fences" {
		t.Fatalf("0 处围栏 PATCH publish 应报 field=fences，实际 %v", er)
	}
	cur := findActivity(t, e.state(admin), did)
	if str(cur["status"]) != "draft" || num(cur["version"]) != dv || len(fenceItems(t, cur)) != 0 {
		t.Fatalf("0 处围栏发布失败后草稿应保持不变: %v", cur)
	}
	// 草稿非法围栏 PATCH：整笔回滚，旧围栏与版本不变。
	d2 := e.fenceBody("草稿围栏回滚", "集合点", []string{"s01"}, mk())
	d2["publish"] = false
	r2 := e.ok(http.MethodPost, "/activities", admin, d2)
	d2id, d2v := str(r2["id"]), num(r2["version"])
	before := e.fenceRowsDB(d2id)
	badPatch := []map[string]any{mk()[0], fencePt("坏半径", lat2, lng2, 20)}
	er = e.fail(http.MethodPatch, "/activities/"+d2id, admin, map[string]any{"fences": badPatch, "version": d2v}, 422, "VALIDATION_ERROR")
	if str(er["field"]) != "fences[1].radius_m" {
		t.Fatalf("草稿非法围栏应定位 fences[1].radius_m，实际 %v", er["field"])
	}
	cur = findActivity(t, e.state(admin), d2id)
	if num(cur["version"]) != d2v || len(fenceItems(t, cur)) != 2 || str(fenceItems(t, cur)[0]["name"]) != "北门" || str(fenceItems(t, cur)[1]["name"]) != "南门" {
		t.Fatalf("非法围栏 PATCH 后草稿围栏应保持原值: %v", cur)
	}
	after := e.fenceRowsDB(d2id)
	if len(after) != 2 || after[0].ID != before[0].ID || after[1].ID != before[1].ID || after[0].RadiusM != 120 || after[1].RadiusM != 200 {
		t.Fatalf("非法围栏 PATCH 后数据库行应保持不变: before=%+v after=%+v", before, after)
	}
	// 给空围栏草稿补两处后成功发布。
	up := e.ok(http.MethodPatch, "/activities/"+did, admin, map[string]any{"fences": mk(), "version": dv})
	dv = num(up["version"])
	cur = findActivity(t, e.state(admin), did)
	if len(fenceItems(t, cur)) != 2 || str(cur["status"]) != "draft" {
		t.Fatalf("空围栏草稿补全后应回显两处且仍为草稿: %v", cur)
	}
	pr := e.ok(http.MethodPatch, "/activities/"+did, admin, map[string]any{"publish": true, "version": dv})
	if str(pr["activity"].(map[string]any)["status"]) != "published" || len(fenceItems(t, pr["activity"].(map[string]any))) != 2 {
		t.Fatalf("补全围栏后发布失败: %v", pr)
	}
	// 草稿显式 fences: null 同样按清空处理。
	nullDraft := e.fenceBody("显式null清围栏", "集合点", []string{"s03"}, mk())
	nullDraft["publish"] = false
	ndr := e.ok(http.MethodPost, "/activities", admin, nullDraft)
	nid, nv := str(ndr["id"]), num(ndr["version"])
	nup := e.ok(http.MethodPatch, "/activities/"+nid, admin, map[string]any{"fences": nil, "version": nv})
	nv = num(nup["version"])
	nact := findActivity(t, e.state(admin), nid)
	if len(fenceItems(t, nact)) != 0 || nact["geo_lat"] != nil || nact["geo_lng"] != nil || e.fenceCountDB(nid) != 0 {
		t.Fatalf("草稿显式 fences:null 应清空围栏与兼容坐标: %v rows=%d", nact, e.fenceCountDB(nid))
	}
	if num(nact["version"]) != nv {
		t.Fatalf("清空围栏后版本应为 %d，实际 %v", nv, nact["version"])
	}
}

func TestFenceLegacyGeoInputAndDraftClearing(t *testing.T) {
	e := newTestEnv(t)
	admin := e.login("admin")

	// 1) 旧版单点 POST（仅 geo_lat/geo_lng/geo_radius_m）→ 恰好 1 处围栏，ID 稳定，名称取 place。
	body := e.activityBody("旧单点兼容发布", 10)
	body["leader_accounts"] = []string{"s01"}
	body["signup_start"] = e.iso(e.now().Add(-2 * time.Hour))
	body["attendance_mode"] = "code"
	cr := e.ok(http.MethodPost, "/activities", admin, body)
	id, v := str(cr["id"]), num(cr["version"])
	act := findActivity(t, e.state(admin), id)
	fs := fenceItems(t, act)
	g := seedVenueGeo["A-LIVE1"]
	if len(fs) != 1 || str(fs[0]["id"]) != legacyFenceID(id) || str(fs[0]["name"]) != "测试集合点" || num(fs[0]["radius_m"]) != g.RadiusM {
		t.Fatalf("旧单点 POST 兼容转换围栏异常: %v", fs)
	}
	if math.Abs(numF(fs[0]["lat"])-g.Lat) > 1e-9 || math.Abs(numF(fs[0]["lng"])-g.Lng) > 1e-9 || nativeFenceCount(e, id) != 1 {
		t.Fatalf("旧单点 POST 中心/落库异常: %v rows=%d", fs[0], nativeFenceCount(e, id))
	}

	// 2) 已发布后仅改旧 geo_radius_m → 单围栏半径生效；名称/ID 保留，写入审计。
	up := e.ok(http.MethodPatch, "/activities/"+id, admin, map[string]any{"geo_radius_m": 260, "version": v})
	v = num(up["version"])
	act = findActivity(t, e.state(admin), id)
	fs = fenceItems(t, act)
	if len(fs) != 1 || str(fs[0]["id"]) != legacyFenceID(id) || str(fs[0]["name"]) != "测试集合点" || num(fs[0]["radius_m"]) != 260 || num(act["geo_radius_m"]) != 260 {
		t.Fatalf("旧 geo_radius_m 修改异常: %v", fs)
	}
	if audits := e.p0bAudits(id, "activity_field_settings"); len(audits) == 0 {
		t.Fatal("旧 geo_radius_m 修改应写审计")
	}
	// 3) 同时修改旧中心与半径。
	up = e.ok(http.MethodPatch, "/activities/"+id, admin, map[string]any{"geo_lat": 25.45, "geo_lng": 119.01, "geo_radius_m": 300, "version": v})
	v = num(up["version"])
	act = findActivity(t, e.state(admin), id)
	fs = fenceItems(t, act)
	if len(fs) != 1 || str(fs[0]["id"]) != legacyFenceID(id) || num(fs[0]["radius_m"]) != 300 || math.Abs(numF(fs[0]["lat"])-25.45) > 1e-9 || math.Abs(numF(fs[0]["lng"])-119.01) > 1e-9 {
		t.Fatalf("旧中心/半径修改异常: %v", fs)
	}
	// 非法旧半径（501）仍按旧字段报错且不改围栏。
	er := e.fail(http.MethodPatch, "/activities/"+id, admin, map[string]any{"geo_radius_m": 501, "version": v}, 422, "VALIDATION_ERROR")
	if str(er["field"]) != "geo_radius_m" {
		t.Fatalf("非法旧半径应报 geo_radius_m，实际 %v", er["field"])
	}
	if fs2 := fenceItems(t, findActivity(t, e.state(admin), id)); len(fs2) != 1 || num(fs2[0]["radius_m"]) != 300 {
		t.Fatalf("非法旧半径不应改动围栏: %v", fs2)
	}

	// 4) 草稿仅旧 geo_* 创建 → 1 处；显式 null 清空经纬度 → 0 处；再回填 → 1 处。
	dBody := map[string]any{"title": "旧单点草稿", "campus": "紫霄校区", "place": "旧地点", "geo_lat": 25.45, "geo_lng": 119.01, "geo_radius_m": 180}
	dr := e.ok(http.MethodPost, "/activities", admin, dBody)
	did, dv := str(dr["id"]), num(dr["version"])
	dfs := fenceItems(t, findActivity(t, e.state(admin), did))
	if len(dfs) != 1 || str(dfs[0]["id"]) != legacyFenceID(did) || str(dfs[0]["name"]) != "旧地点" || num(dfs[0]["radius_m"]) != 180 {
		t.Fatalf("旧单点草稿围栏回显异常: %v", dfs)
	}
	up = e.ok(http.MethodPatch, "/activities/"+did, admin, map[string]any{"geo_lat": nil, "geo_lng": nil, "version": dv})
	dv = num(up["version"])
	da := findActivity(t, e.state(admin), did)
	if len(fenceItems(t, da)) != 0 || da["geo_lat"] != nil || da["geo_lng"] != nil || e.fenceCountDB(did) != 0 {
		t.Fatalf("草稿显式 null 经纬度应清空围栏: %v rows=%d", da, e.fenceCountDB(did))
	}
	up = e.ok(http.MethodPatch, "/activities/"+did, admin, map[string]any{"geo_lat": 25.45, "geo_lng": 119.01, "geo_radius_m": 180, "version": dv})
	dv = num(up["version"])
	dfs = fenceItems(t, findActivity(t, e.state(admin), did))
	if len(dfs) != 1 || str(dfs[0]["id"]) != legacyFenceID(did) || str(dfs[0]["name"]) != "旧地点" || num(dfs[0]["radius_m"]) != 180 {
		t.Fatalf("草稿重新回填旧坐标后围栏异常: %v", dfs)
	}

	// 5) 草稿部分坐标（只填纬度）已填项不完整 → 草稿保存即拒绝。
	part := map[string]any{"title": "半填坐标草稿", "campus": "紫霄校区", "geo_lat": 25.45}
	er = e.fail(http.MethodPost, "/activities", admin, part, 422, "VALIDATION_ERROR")
	if str(er["field"]) != "geo_lng" {
		t.Fatalf("草稿只填纬度应报 geo_lng，实际 %v", er["field"])
	}
	// 6) place 为空时旧单点围栏名回退“活动场地”。
	noPlace := map[string]any{"title": "无名旧点草稿", "campus": "紫霄校区", "geo_lat": 25.45, "geo_lng": 119.01}
	nr := e.ok(http.MethodPost, "/activities", admin, noPlace)
	nfs := fenceItems(t, findActivity(t, e.state(admin), str(nr["id"])))
	if len(nfs) != 1 || str(nfs[0]["name"]) != "活动场地" {
		t.Fatalf("place 为空应回退活动场地: %v", nfs)
	}
}

func nativeFenceCount(e *testEnv, id string) int { return e.fenceCountDB(id) }

func TestFenceLegacyRecordSnapshotCompat(t *testing.T) {
	e := newTestEnv(t)
	admin, stu2 := e.login("admin"), e.login("stu2")

	// 种子事件（模拟旧库迁移前的考勤）没有围栏快照：radius 回退活动半径口径，不伪造名称。
	hs := e.state(admin)
	rec := recordOfStudent(t, hs, "A-B01", "U-STU2")
	gin, _ := rec["geo_in"].(map[string]any)
	if gin == nil || str(gin["status"]) != "ok" {
		t.Fatalf("旧记录 geo_in 缺失: %v", rec["geo_in"])
	}
	if num(gin["radius_m"]) != seedVenueGeo["A-B01"].RadiusM {
		t.Fatalf("旧事件缺快照时 radius 应回退活动半径 %d，实际 %v", seedVenueGeo["A-B01"].RadiusM, gin["radius_m"])
	}
	if str(gin["fence_id"]) != "" {
		t.Fatalf("旧事件 fence_id 应为空串而非伪造: %v", gin["fence_id"])
	}
	if _, has := gin["fence_name"]; has {
		t.Fatalf("旧事件不应伪造 fence_name: %v", gin)
	}
	for _, k := range []string{"lat", "lng"} {
		if _, leaked := gin[k]; leaked {
			t.Fatalf("记录 geo_in 不应暴露原始坐标 %s: %v", k, gin)
		}
	}
	if rec["geo_out"] != nil {
		t.Fatalf("缺签退记录 geo_out 应为 null: %v", rec["geo_out"])
	}
	// 种子拦截日志无围栏名（不伪造），但保留当时半径 200 与距离。
	c29 := recordOfStudent(t, hs, "A-C01", "U-C29")
	rejs, _ := c29["geo_rejections"].([]any)
	if len(rejs) != 1 {
		t.Fatalf("A-C01/U-C29 拦截条数异常: %v", c29["geo_rejections"])
	}
	rj := rejs[0].(map[string]any)
	if str(rj["result"]) != "out_of_range" || math.Abs(numF(rj["distance_m"])-642.5) > 0.01 || num(rj["radius_m"]) != seedVenueGeo["A-C01"].RadiusM {
		t.Fatalf("旧拦截记录基本字段异常: %v", rj)
	}
	if _, has := rj["fence_name"]; has {
		t.Fatalf("旧拦截记录不应伪造 fence_name: %v", rj)
	}
	// 种子考勤事件全部保持“缺快照”旧形态；种子活动各有一处围栏且学生端仅公开。
	if n := p0bCount(e, `SELECT count(*) FROM attendance_events WHERE fence_id<>'' OR fence_name<>'' OR radius_m IS NOT NULL OR tolerance_m IS NOT NULL`); n != 0 {
		t.Fatalf("种子旧事件不应补写快照，实际 %d 条", n)
	}
	actAdmin := findActivity(t, e.state(admin), "A-B01")
	if fs := fenceItems(t, actAdmin); len(fs) != 1 || num(fs[0]["radius_m"]) != seedVenueGeo["A-B01"].RadiusM {
		t.Fatalf("旧活动应显示为一处围栏: %v", fs)
	}
	actStu := findActivity(t, e.state(stu2), "A-B01")
	fsStu := fenceItems(t, actStu)
	if len(fsStu) != 1 || len(fsStu[0]) != 3 {
		t.Fatalf("学生端旧活动围栏应仅公开名称与半径: %v", fsStu)
	}
	if _, ok := actStu["geo_lat"]; ok {
		t.Fatalf("学生端不应看到旧活动 geo_lat: %v", actStu)
	}
	_ = time.Second
}
