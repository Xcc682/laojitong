package app

import (
	"context"
	"math"
	"net/http"
	"testing"
	"time"
)

// ============================================================================
// P0C 集成测试（一）：迁移幂等、旧单点回填、多围栏生命周期与回读权限
// ============================================================================

func (e *testEnv) insertLegacyActivity(id, title, place string, lat, lng *float64, radius int, status string) {
	e.t.Helper()
	now := e.now().Truncate(time.Second)
	var start, end any
	if status != "draft" {
		start = now.Add(2 * time.Hour)
		end = now.Add(4 * time.Hour)
	}
	var latArg, lngArg any
	if lat != nil {
		latArg = *lat
	}
	if lng != nil {
		lngArg = *lng
	}
	e.exec(`INSERT INTO activities(id,term_id,college_id,owner_id,title,campus,place,task,standard,notes,capacity,start_at,end_at,deadline,status,created_at,updated_at,version,geo_lat,geo_lng,geo_radius_m,attendance_mode)
		SELECT $1,term_id,college_id,owner_id,$2,'紫霄校区',$3,'旧任务','旧标准','旧备注',10,$4,$5,$4,$6,$7,$7,1,$8,$9,$10,'code' FROM activities WHERE id='A-101'`,
		id, title, place, start, end, status, now, latArg, lngArg, radius)
}

func TestFenceMigrationLegacySinglePoint(t *testing.T) {
	e := newTestEnv(t)
	admin, s01 := e.login("admin"), e.login("s01")

	// 新库种子与迁移后的旧库一致：每场种子活动都恰有一处围栏（含草稿 A-DRAFT1）。
	if n := p0bCount(e, `SELECT count(*) FROM activities a WHERE NOT EXISTS (SELECT 1 FROM activity_fences f WHERE f.activity_id=a.id)`); n != 0 {
		t.Fatalf("新库种子活动应有且仅有一处围栏，缺少围栏的活动数=%d", n)
	}
	seed101 := e.fenceRowsDB("A-101")
	if len(seed101) != 1 || seed101[0].ID != legacyFenceID("A-101") || seed101[0].RadiusM != seedVenueGeo["A-101"].RadiusM {
		t.Fatalf("种子 A-101 围栏不符合预期: %+v", seed101)
	}
	if math.Abs(seed101[0].Lat-seedVenueGeo["A-101"].Lat) > 1e-9 || math.Abs(seed101[0].Lng-seedVenueGeo["A-101"].Lng) > 1e-9 {
		t.Fatalf("种子 A-101 围栏中心漂移: %+v", seed101)
	}

	// 模拟旧演示库：只有 activities.geo_lat/geo_lng/geo_radius_m，没有 activity_fences 行。
	legLat, legLng := 25.511975, 119.045038 // 清理食堂 A-D9C8259F 的已知中心
	lat2, lng2 := 25.5118, 119.04833
	e.insertLegacyActivity("A-LEG1", "清理食堂", "食堂北侧广场", &legLat, &legLng, 200, "published")
	e.insertLegacyActivity("A-LEG2", "旧单点活动", "", &lat2, &lng2, 150, "published")
	e.insertLegacyActivity("A-LEG3", "无坐标草稿", "无坐标", nil, nil, 150, "draft")
	if n := e.fenceCountDB("A-LEG1"); n != 0 {
		t.Fatalf("模拟旧库 A-LEG1 迁移前不应有围栏行，实际 %d", n)
	}
	// 迁移前读模型也应无损显示旧单点为兼容的一处（不落库、不伪造），ID/名称/半径与迁移后一致。
	pre := fenceItems(t, findActivity(t, e.state(admin), "A-LEG1"))
	if len(pre) != 1 || str(pre[0]["id"]) != legacyFenceID("A-LEG1") || str(pre[0]["name"]) != "食堂北侧广场" || num(pre[0]["radius_m"]) != 200 ||
		math.Abs(numF(pre[0]["lat"])-legLat) > 1e-9 || math.Abs(numF(pre[0]["lng"])-legLng) > 1e-9 {
		t.Fatalf("迁移前读模型合成旧单点围栏异常: %v", pre)
	}
	if pre2 := fenceItems(t, findActivity(t, e.state(admin), "A-LEG2")); len(pre2) != 1 || str(pre2[0]["name"]) != "活动场地" {
		t.Fatalf("迁移前旧点 place 为空应回退活动场地: %v", pre2)
	}
	if e.fenceCountDB("A-LEG1") != 0 || e.fenceCountDB("A-LEG2") != 0 {
		t.Fatal("读模型合成兼容围栏不应提前落库")
	}
	ctx := context.Background()
	// 重复迁移：连续执行两次 ensureSchema，不重复插、不丢旧点、半径/中心不漂移。
	for i := 0; i < 2; i++ {
		if err := ensureSchema(ctx, e.app.DB); err != nil {
			t.Fatalf("第 %d 次迁移失败: %v", i+1, err)
		}
	}
	r1 := e.fenceRowsDB("A-LEG1")
	if len(r1) != 1 {
		t.Fatalf("旧单点 A-LEG1 应回填恰好 1 处围栏，实际 %d: %+v", len(r1), r1)
	}
	if r1[0].ID != legacyFenceID("A-LEG1") || r1[0].Name != "食堂北侧广场" || r1[0].RadiusM != 200 || r1[0].SortOrd != 0 {
		t.Fatalf("A-LEG1 回填围栏元数据不正确: %+v", r1[0])
	}
	if math.Abs(r1[0].Lat-legLat) > 1e-9 || math.Abs(r1[0].Lng-legLng) > 1e-9 {
		t.Fatalf("A-LEG1 回填中心漂移: %+v want (%.6f,%.6f)", r1[0], legLat, legLng)
	}
	var dbLat, dbLng float64
	var dbR int
	if err := e.app.DB.QueryRow(ctx, `SELECT geo_lat,geo_lng,geo_radius_m FROM activities WHERE id='A-LEG1'`).Scan(&dbLat, &dbLng, &dbR); err != nil {
		t.Fatalf("读取旧活动坐标失败: %v", err)
	}
	if math.Abs(dbLat-legLat) > 1e-9 || math.Abs(dbLng-legLng) > 1e-9 || dbR != 200 {
		t.Fatalf("迁移不应改动 activities 旧字段: lat=%v lng=%v r=%d", dbLat, dbLng, dbR)
	}
	r2 := e.fenceRowsDB("A-LEG2")
	if len(r2) != 1 || r2[0].Name != "活动场地" || r2[0].RadiusM != 150 {
		t.Fatalf("place 为空的旧点应回填名称「活动场地」: %+v", r2)
	}
	if rows := e.fenceRowsDB("A-LEG3"); len(rows) != 0 {
		t.Fatalf("无坐标旧活动不应回填围栏: %+v", rows)
	}

	// 已是多围栏的活动再次迁移不得被压缩或覆盖。
	baseLat, baseLng := 25.5118, 119.04833
	nLat, nLng := geoOffset(baseLat, baseLng, 80, 0)
	sLat, sLng := geoOffset(baseLat, baseLng, -80, 20)
	body := e.fenceBody("迁移不覆盖多点", "集合点", []string{"s01"}, []map[string]any{
		fencePt("食堂北门", nLat, nLng, 120), fencePt("食堂南门", sLat, sLng, 200),
	})
	cr := e.ok(http.MethodPost, "/activities", admin, body)
	mid := str(cr["id"])
	before := e.fenceRowsDB(mid)
	if len(before) != 2 {
		t.Fatalf("多围栏活动创建后应有 2 处围栏，实际 %d", len(before))
	}
	if err := ensureSchema(ctx, e.app.DB); err != nil {
		t.Fatalf("多围栏活动存在时迁移失败: %v", err)
	}
	after := e.fenceRowsDB(mid)
	if len(after) != 2 || after[0].ID != before[0].ID || after[1].ID != before[1].ID || after[0].Name != "食堂北门" || after[1].Name != "食堂南门" {
		t.Fatalf("重复迁移破坏了多围栏数据: before=%+v after=%+v", before, after)
	}
	if rows := e.fenceRowsDB("A-LEG1"); len(rows) != 1 {
		t.Fatalf("再次迁移后 A-LEG1 围栏数应仍为 1，实际 %d", len(rows))
	}

	// API 回读：旧单点显示为一处；管理员/审核端完整，学生端仅公开名称与半径。
	actAdmin := findActivity(t, e.state(admin), "A-LEG1")
	fsAdmin := fenceItems(t, actAdmin)
	if len(fsAdmin) != 1 || str(fsAdmin[0]["id"]) != legacyFenceID("A-LEG1") || str(fsAdmin[0]["name"]) != "食堂北侧广场" || num(fsAdmin[0]["radius_m"]) != 200 {
		t.Fatalf("管理员回读旧单点围栏异常: %v", fsAdmin)
	}
	if math.Abs(numF(fsAdmin[0]["lat"])-legLat) > 1e-9 || math.Abs(numF(fsAdmin[0]["lng"])-legLng) > 1e-9 {
		t.Fatalf("管理员回读旧单点中心异常: %v", fsAdmin[0])
	}
	if num(actAdmin["geo_radius_m"]) != 200 || math.Abs(numF(actAdmin["geo_lat"])-legLat) > 1e-9 {
		t.Fatalf("旧单点 geo_* 兼容字段异常: %v", actAdmin)
	}
	actStu := findActivity(t, e.state(s01), "A-LEG1")
	fsStu := fenceItems(t, actStu)
	if len(fsStu) != 1 || len(fsStu[0]) != 3 {
		t.Fatalf("学生端围栏应只有公开字段 {id,name,radius_m}: %v", fsStu)
	}
	if _, leaked := fsStu[0]["lat"]; leaked {
		t.Fatalf("学生端围栏泄露纬度: %v", fsStu[0])
	}
	if _, leaked := fsStu[0]["lng"]; leaked {
		t.Fatalf("学生端围栏泄露经度: %v", fsStu[0])
	}
	if _, leaked := actStu["geo_lat"]; leaked {
		t.Fatalf("学生端活动泄露 geo_lat: %v", actStu)
	}
}

func TestFenceMultiCreateEditReadbackAndRoles(t *testing.T) {
	e := newTestEnv(t)
	admin := e.login("admin")
	const baseLat, baseLng = 25.5118, 119.04833
	nLat, nLng := geoOffset(baseLat, baseLng, 80, 0)
	sLat, sLng := geoOffset(baseLat, baseLng, -80, 20)
	eLat, eLng := geoOffset(baseLat, baseLng, 10, 90)

	// 1) 新建草稿两处不同半径围栏。
	body := e.fenceBody("多围栏生命周期", "食堂区域", []string{"s01"}, []map[string]any{
		fencePt("食堂北门", nLat, nLng, 120), fencePt("食堂南门", sLat, sLng, 200),
	})
	body["publish"] = false
	cr := e.ok(http.MethodPost, "/activities", admin, body)
	id, v := str(cr["id"]), num(cr["version"])
	act := findActivity(t, e.state(admin), id)
	fs := fenceItems(t, act)
	if len(fs) != 2 || str(fs[0]["name"]) != "食堂北门" || str(fs[1]["name"]) != "食堂南门" {
		t.Fatalf("草稿两处围栏回读异常: %v", fs)
	}
	for i, f := range fs {
		if len(f) != 5 || str(f["id"]) == "" || f["lat"] == nil || f["lng"] == nil {
			t.Fatalf("管理员围栏项应含完整 id,name,lat,lng,radius_m: [%d]=%v", i, f)
		}
	}
	idA, idB := str(fs[0]["id"]), str(fs[1]["id"])
	if idA == idB || num(fs[0]["radius_m"]) != 120 || num(fs[1]["radius_m"]) != 200 {
		t.Fatalf("围栏 ID 或半径异常: %v", fs)
	}
	if math.Abs(numF(fs[0]["lat"])-nLat) > 1e-9 || math.Abs(numF(act["geo_lat"])-nLat) > 1e-9 || num(act["geo_radius_m"]) != 120 {
		t.Fatalf("首围栏 geo_* 兼容字段未同步: fence0=%v act geo=%v/%v", fs[0], act["geo_lat"], act["geo_radius_m"])
	}
	rows := e.fenceRowsDB(id)
	if len(rows) != 2 || rows[0].SortOrd != 0 || rows[1].SortOrd != 1 || rows[0].ID != idA || rows[1].ID != idB {
		t.Fatalf("草稿围栏落库顺序异常: %+v", rows)
	}

	// 2) 编辑：保留已有 ID、改名/移动/调整半径、换序、新增一处；旧行整体替换。
	n2Lat, n2Lng := geoOffset(nLat, nLng, 5, 5)
	edit := []map[string]any{
		{"id": idB, "name": "食堂南门", "lat": n2Lat, "lng": n2Lng, "radius_m": 220},
		{"id": idA, "name": "食堂北门", "lat": nLat, "lng": nLng, "radius_m": 140},
		fencePt("食堂东门", eLat, eLng, 80),
	}
	up := e.ok(http.MethodPatch, "/activities/"+id, admin, map[string]any{"fences": edit, "version": v})
	v = num(up["version"])
	act = findActivity(t, e.state(admin), id)
	fs = fenceItems(t, act)
	if len(fs) != 3 {
		t.Fatalf("编辑后应有 3 处围栏，实际 %d: %v", len(fs), fs)
	}
	idC := str(fs[2]["id"])
	if str(fs[0]["id"]) != idB || str(fs[1]["id"]) != idA || idC == "" || idC == idA || idC == idB {
		t.Fatalf("编辑后围栏顺序/ID 不稳定: %v", fs)
	}
	if str(fs[0]["name"]) != "食堂南门" || num(fs[0]["radius_m"]) != 220 || num(fs[1]["radius_m"]) != 140 || num(fs[2]["radius_m"]) != 80 {
		t.Fatalf("编辑后围栏字段未生效: %v", fs)
	}
	if math.Abs(numF(fs[0]["lat"])-n2Lat) > 1e-9 || math.Abs(numF(act["geo_lat"])-n2Lat) > 1e-9 || num(act["geo_radius_m"]) != 220 {
		t.Fatalf("编辑后首围栏兼容字段未同步: %v / %v", fs[0], act["geo_lat"])
	}
	if rows := e.fenceRowsDB(id); len(rows) != 3 || rows[0].ID != idB || rows[1].ID != idA || rows[2].ID != idC || rows[2].SortOrd != 2 {
		t.Fatalf("编辑后数据库围栏未原子替换: %+v", rows)
	}

	// 3) 删除一处并调整顺序。
	up = e.ok(http.MethodPatch, "/activities/"+id, admin, map[string]any{"fences": []map[string]any{
		{"id": idA, "name": "食堂北大门", "lat": nLat, "lng": nLng, "radius_m": 150},
		{"id": idC, "name": "食堂东门", "lat": eLat, "lng": eLng, "radius_m": 80},
	}, "version": v})
	v = num(up["version"])
	act = findActivity(t, e.state(admin), id)
	fs = fenceItems(t, act)
	if len(fs) != 2 || str(fs[0]["id"]) != idA || str(fs[0]["name"]) != "食堂北大门" || str(fs[1]["id"]) != idC || num(act["geo_radius_m"]) != 150 {
		t.Fatalf("删除后围栏回读异常: %v", fs)
	}
	if rows := e.fenceRowsDB(id); len(rows) != 2 || rows[0].ID != idA || rows[1].ID != idC {
		t.Fatalf("删除后数据库围栏数应为 2: %+v", rows)
	}

	// 4) 草稿清空（fences: []）：0 处允许；读模型不回退旧 geo、不伪造围栏。
	up = e.ok(http.MethodPatch, "/activities/"+id, admin, map[string]any{"fences": []any{}, "version": v})
	v = num(up["version"])
	act = findActivity(t, e.state(admin), id)
	fs = fenceItems(t, act)
	if len(fs) != 0 || act["geo_lat"] != nil || act["geo_lng"] != nil {
		t.Fatalf("清空草稿围栏后应回显 [] 且 geo 为空: fences=%v geo=%v/%v", fs, act["geo_lat"], act["geo_lng"])
	}
	if e.fenceCountDB(id) != 0 {
		t.Fatalf("清空草稿后数据库围栏行应删除")
	}
	// 用 fences: null 重新设置两处。
	reSet := []map[string]any{fencePt("操场北", nLat, nLng, 90), fencePt("操场南", sLat, sLng, 130)}
	up = e.ok(http.MethodPatch, "/activities/"+id, admin, map[string]any{"fences": reSet, "version": v})
	v = num(up["version"])
	act = findActivity(t, e.state(admin), id)
	fs = fenceItems(t, act)
	if len(fs) != 2 || str(fs[0]["name"]) != "操场北" || num(act["geo_radius_m"]) != 90 {
		t.Fatalf("重新设置围栏失败: %v", fs)
	}
	origID1, origID2 := str(fs[0]["id"]), str(fs[1]["id"])

	// 5) 草稿发布（不重传 fences）：两处保留，版本递增，状态 published。
	pr := e.ok(http.MethodPatch, "/activities/"+id, admin, map[string]any{"publish": true, "version": v})
	v = num(pr["version"])
	act = findActivity(t, e.state(admin), id)
	fs = fenceItems(t, act)
	if str(act["status"]) != "published" || len(fs) != 2 || str(fs[0]["id"]) != origID1 || str(fs[1]["id"]) != origID2 {
		t.Fatalf("草稿发布后围栏应保留两处: status=%v fences=%v", act["status"], fs)
	}

	// 6) 权限读模型：管理员完整坐标；学生（含带队学生）仅公开名称与半径。
	for _, acct := range []string{"s01", "s04"} {
		sa := findActivity(t, e.state(e.login(acct)), id)
		sf := fenceItems(t, sa)
		if len(sf) != 2 {
			t.Fatalf("%s 学生端围栏数量异常: %v", acct, sf)
		}
		for _, f := range sf {
			if len(f) != 3 || str(f["id"]) == "" || str(f["name"]) == "" || f["radius_m"] == nil {
				t.Fatalf("%s 学生端围栏应仅含 id/name/radius_m: %v", acct, f)
			}
			if _, ok := f["lat"]; ok {
				t.Fatalf("%s 学生端围栏泄露 lat: %v", acct, f)
			}
			if _, ok := f["lng"]; ok {
				t.Fatalf("%s 学生端围栏泄露 lng: %v", acct, f)
			}
		}
		if _, ok := sa["geo_lat"]; ok {
			t.Fatalf("%s 学生端泄露 geo_lat: %v", acct, sa)
		}
		if num(sa["geo_radius_m"]) != 90 {
			t.Fatalf("%s 学生端首围栏半径兼容字段异常: %v", acct, sa["geo_radius_m"])
		}
	}

	// 7) 仅切换核验方式 / 仅改备注 / 旧客户端回传等同首围栏的 geo_*：均不得把多点压成单点。
	for _, tc := range []struct {
		name string
		body func() map[string]any
	}{
		{"仅切换核验方式", func() map[string]any { return map[string]any{"attendance_mode": "qr", "version": v} }},
		{"仅改备注", func() map[string]any { return map[string]any{"notes": "只改备注，不动围栏", "version": v} }},
		{"旧 geo_* 等同当前首围栏并改备注", func() map[string]any {
			return map[string]any{"geo_lat": nLat, "geo_lng": nLng, "geo_radius_m": 90, "notes": "旧字段等同不改", "version": v}
		}},
	} {
		up = e.ok(http.MethodPatch, "/activities/"+id, admin, tc.body())
		v = num(up["version"])
		act = findActivity(t, e.state(admin), id)
		fs = fenceItems(t, act)
		if len(fs) != 2 || str(fs[0]["id"]) != origID1 || str(fs[1]["id"]) != origID2 || str(fs[0]["name"]) != "操场北" || str(fs[1]["name"]) != "操场南" {
			t.Fatalf("%s 后多点围栏被改写: %v", tc.name, fs)
		}
		if e.fenceCountDB(id) != 2 {
			t.Fatalf("%s 后数据库围栏数应保持 2", tc.name)
		}
	}

	// 8) 已发布活动调整围栏：允许、version+1、原子替换、写 activity_field_settings 审计。
	s2Lat, s2Lng := geoOffset(sLat, sLng, 10, 0)
	editPub := []map[string]any{
		{"id": origID1, "name": "操场北区", "lat": nLat, "lng": nLng, "radius_m": 110},
		{"id": origID2, "name": "操场南区", "lat": s2Lat, "lng": s2Lng, "radius_m": 210},
	}
	up = e.ok(http.MethodPatch, "/activities/"+id, admin, map[string]any{"fences": editPub, "version": v})
	v = num(up["version"])
	act = findActivity(t, e.state(admin), id)
	fs = fenceItems(t, act)
	if len(fs) != 2 || str(fs[0]["id"]) != origID1 || str(fs[1]["id"]) != origID2 || num(fs[0]["radius_m"]) != 110 || num(fs[1]["radius_m"]) != 210 || str(fs[0]["name"]) != "操场北区" {
		t.Fatalf("已发布调整围栏回读异常: %v", fs)
	}
	if rows := e.fenceRowsDB(id); len(rows) != 2 || rows[0].RadiusM != 110 || rows[1].RadiusM != 210 || rows[1].Name != "操场南区" {
		t.Fatalf("已发布调整围栏落库异常: %+v", rows)
	}
	audits := e.p0bAudits(id, "activity_field_settings")
	if len(audits) == 0 {
		t.Fatal("已发布调整围栏应写 activity_field_settings 审计")
	}
	lastAudit := audits[len(audits)-1]
	if num(lastAudit.Detail["fence_count"]) != 2 || lastAudit.Detail["fences_changed"] != true {
		t.Fatalf("审计 detail 缺少围栏信息: %+v", lastAudit.Detail)
	}

	// 9) 已发布调整围栏失败整笔回滚：版本、旧围栏、数据库行均不变。
	badFences := []map[string]any{
		{"id": origID1, "name": "操场北区", "lat": nLat, "lng": nLng, "radius_m": 110},
		{"id": origID2, "name": "操场南区", "lat": s2Lat, "lng": s2Lng, "radius_m": 501},
	}
	e.fail(http.MethodPatch, "/activities/"+id, admin, map[string]any{"fences": badFences, "version": v}, 422, "VALIDATION_ERROR")
	act = findActivity(t, e.state(admin), id)
	if num(act["version"]) != v || len(fenceItems(t, act)) != 2 || num(fenceItems(t, act)[1]["radius_m"]) != 210 {
		t.Fatalf("非法围栏修改不应改动活动或旧围栏: %v", act)
	}
	if rows := e.fenceRowsDB(id); len(rows) != 2 || rows[1].RadiusM != 210 {
		t.Fatalf("非法围栏修改后数据库旧围栏应保留: %+v", rows)
	}

	// 10) 锁定字段仍锁定：标题变更与 fences 同时提交 → FIELD_LOCKED，且围栏不被部分修改。
	er := e.fail(http.MethodPatch, "/activities/"+id, admin, map[string]any{"title": "改名", "fences": []map[string]any{
		fencePt("新围栏", nLat, nLng, 150),
	}, "version": v}, 409, "FIELD_LOCKED")
	if str(er["field"]) != "title" {
		t.Fatalf("已发布修改标题应定位 title，实际 %v", er["field"])
	}
	if rows := e.fenceRowsDB(id); len(rows) != 2 || rows[0].ID != origID1 {
		t.Fatalf("FIELD_LOCKED 不应部分修改围栏: %+v", rows)
	}

	// 11) 未传 fences 且显式改动旧 geo_*（仅半径）→ 按单围栏兼容处理，沿用首围栏 ID/名称。
	up = e.ok(http.MethodPatch, "/activities/"+id, admin, map[string]any{"geo_radius_m": 260, "version": v})
	v = num(up["version"])
	act = findActivity(t, e.state(admin), id)
	fs = fenceItems(t, act)
	if len(fs) != 1 || str(fs[0]["id"]) != origID1 || str(fs[0]["name"]) != "操场北区" || num(fs[0]["radius_m"]) != 260 {
		t.Fatalf("旧 geo_radius_m 改动应按单围栏处理并保留首围栏 ID/名称: %v", fs)
	}
	if math.Abs(numF(fs[0]["lat"])-nLat) > 1e-9 || math.Abs(numF(fs[0]["lng"])-nLng) > 1e-9 || num(act["geo_radius_m"]) != 260 {
		t.Fatalf("旧半径改动后中心/兼容字段异常: %v", fs[0])
	}
	if rows := e.fenceRowsDB(id); len(rows) != 1 || rows[0].ID != origID1 || rows[0].RadiusM != 260 {
		t.Fatalf("旧半径改动后数据库应剩 1 处围栏: %+v", rows)
	}
	// 活动在 state 中仍只出现一次（没有因多表关联重复计数）。
	n := 0
	for _, a := range e.state(admin)["activities"].([]any) {
		if str(a.(map[string]any)["id"]) == id {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("活动在 state 中应仅出现一次，实际 %d", n)
	}
}
