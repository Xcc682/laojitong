package app

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"strings"
	"testing"
	"time"
)

// ============================================================================
// P0C：多签到围栏、命中判定与记录快照 —— 单测 + 集成测试辅助
// 测试库由 LJT_TEST_DATABASE_URL 显式指定为新建独立库；绝不触碰演示库 laoji。
// ============================================================================

type fenceRowT struct {
	ID, Name         string
	Lat, Lng         float64
	RadiusM, SortOrd int
}

func (e *testEnv) fenceRowsDB(actID string) []fenceRowT {
	e.t.Helper()
	rows, err := e.app.DB.Query(context.Background(), `SELECT id,name,lat,lng,radius_m,sort_order FROM activity_fences WHERE activity_id=$1 ORDER BY sort_order,id`, actID)
	if err != nil {
		e.t.Fatalf("查询围栏失败: %v", err)
	}
	defer rows.Close()
	var out []fenceRowT
	for rows.Next() {
		var r fenceRowT
		if err := rows.Scan(&r.ID, &r.Name, &r.Lat, &r.Lng, &r.RadiusM, &r.SortOrd); err != nil {
			e.t.Fatalf("扫描围栏失败: %v", err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		e.t.Fatalf("读取围栏失败: %v", err)
	}
	return out
}

func (e *testEnv) fenceCountDB(actID string) int {
	return p0bCount(e, `SELECT count(*) FROM activity_fences WHERE activity_id=$1`, actID)
}

func fencePt(name string, lat, lng float64, radius int) map[string]any {
	return map[string]any{"name": name, "lat": lat, "lng": lng, "radius_m": radius}
}

func fenceCloneMap(in map[string]any) map[string]any {
	raw, err := json.Marshal(in)
	if err != nil {
		panic(err)
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		panic(err)
	}
	return out
}

func fenceItems(t *testing.T, act map[string]any) []map[string]any {
	t.Helper()
	raw, ok := act["fences"].([]any)
	if !ok {
		t.Fatalf("活动缺少 fences 数组: %v", act)
	}
	out := make([]map[string]any, 0, len(raw))
	for _, it := range raw {
		m, ok := it.(map[string]any)
		if !ok {
			t.Fatalf("fences 项不是对象: %v", it)
		}
		out = append(out, m)
	}
	return out
}

func (e *testEnv) fenceBody(title, place string, leaders []string, fences any) map[string]any {
	w := e.p0bWindowOn(1, 10, 0, 12, 0)
	return map[string]any{
		"title": title, "campus": "紫霄校区", "place": place,
		"task": "围栏测试区域清扫", "standard": "分区验收合格", "notes": "围栏测试备注",
		"capacity":        20,
		"start_at":        e.iso(w.StartAt),
		"end_at":          e.iso(w.EndAt),
		"signup_start":    e.iso(w.SignupStart),
		"deadline":        e.iso(w.Deadline),
		"leader_accounts": append([]string{}, leaders...),
		"fences":          fences,
		"attendance_mode": "code",
		"publish":         true,
	}
}

func (e *testEnv) fenceVersion(tok, actID string) int {
	e.t.Helper()
	return num(findActivity(e.t, e.state(tok), actID)["version"])
}

func (e *testEnv) fenceApplyApprove(actID, studentAcct, leaderAcct string) (eid string, ver int) {
	e.t.Helper()
	r := e.ok(http.MethodPut, "/activities/"+actID+"/enrollment", e.login(studentAcct), map[string]any{"active": true})
	eid, ver = str(r["id"]), num(r["version"])
	e.ok(http.MethodPost, "/activities/"+actID+"/applications/"+eid, e.login(leaderAcct), map[string]any{"approve": true, "version": ver})
	return eid, ver
}

// fenceOpenNow 把活动平移到当前时刻（10 分钟前开始、25 分钟后结束）并开场；返回新版本。
func (e *testEnv) fenceOpenNow(actID string) int {
	e.t.Helper()
	now := e.now().Truncate(time.Second)
	e.exec(`UPDATE activities SET start_at=$2, deadline=$2, end_at=$3 WHERE id=$1`, actID, now.Add(-10*time.Minute), now.Add(25*time.Minute))
	v := e.fenceVersion(e.login("admin"), actID)
	r := e.ok(http.MethodPost, "/activities/"+actID+"/actions", e.login("admin"), map[string]any{"action": "open", "version": v})
	return num(r["version"])
}

func (e *testEnv) fenceRoundCode(actID, tok string) string {
	e.t.Helper()
	r := e.ok(http.MethodPost, "/activities/"+actID+"/rounds", tok, map[string]any{})
	code := str(r["code"])
	if code == "" {
		e.t.Fatalf("未返回现场码: %v", r)
	}
	return code
}

func (e *testEnv) fenceAttend(tok, actID, kind, code, method string, lat, lng, acc float64, device string, extra ...reqOpt) hresp {
	opts := []reqOpt{withGeo(lat, lng, acc)}
	if device != "" {
		opts = append(opts, withDevice(device))
	}
	opts = append(opts, extra...)
	return e.req(http.MethodPost, "/activities/"+actID+"/attendance", tok, map[string]any{"kind": kind, "code": code, "method": method}, opts...)
}

type fenceEventRow struct {
	ID, FenceID, FenceName string
	RadiusM                *int
	ToleranceM             *float64
	DistanceM, AccuracyM   *float64
	Lat, Lng               float64
}

func (e *testEnv) fenceEvent(actID, studentID, kind string) fenceEventRow {
	e.t.Helper()
	var r fenceEventRow
	err := e.app.DB.QueryRow(context.Background(), `SELECT id,COALESCE(fence_id,''),COALESCE(fence_name,''),radius_m,tolerance_m,distance_m,accuracy_m,COALESCE(lat,0),COALESCE(lng,0)
		FROM attendance_events WHERE activity_id=$1 AND student_id=$2 AND kind=$3`, actID, studentID, kind).
		Scan(&r.ID, &r.FenceID, &r.FenceName, &r.RadiusM, &r.ToleranceM, &r.DistanceM, &r.AccuracyM, &r.Lat, &r.Lng)
	if isNoRows(err) {
		e.t.Fatalf("未找到考勤事件: activity=%s student=%s kind=%s", actID, studentID, kind)
	}
	if err != nil {
		e.t.Fatalf("读取考勤事件失败: %v", err)
	}
	return r
}

func (e *testEnv) fenceEventCount(actID, studentID string) int {
	return p0bCount(e, `SELECT count(*) FROM attendance_events WHERE activity_id=$1 AND student_id=$2`, actID, studentID)
}

type fenceRejRow struct {
	Result, FenceID, FenceName string
	RadiusM                    int
	DistanceM, AccuracyM       *float64
}

func (e *testEnv) fenceRejectionsDB(actID, studentID string) []fenceRejRow {
	e.t.Helper()
	rows, err := e.app.DB.Query(context.Background(), `SELECT result,distance_m,accuracy_m,radius_m,COALESCE(fence_id,''),COALESCE(fence_name,'') FROM geo_rejections WHERE activity_id=$1 AND student_id=$2 ORDER BY id`, actID, studentID)
	if err != nil {
		e.t.Fatalf("查询拦截记录失败: %v", err)
	}
	defer rows.Close()
	var out []fenceRejRow
	for rows.Next() {
		var r fenceRejRow
		if err := rows.Scan(&r.Result, &r.DistanceM, &r.AccuracyM, &r.RadiusM, &r.FenceID, &r.FenceName); err != nil {
			e.t.Fatalf("扫描拦截记录失败: %v", err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		e.t.Fatalf("读取拦截记录失败: %v", err)
	}
	return out
}

func fenceApprox(a, b, tol float64) bool { return math.Abs(a-b) <= tol }

// ============================================================================
// 单测：坐标转换往返（与 web/src/amapGeo.js、mini/src/mapPoint.js 同公式）
// ============================================================================

const (
	fenceGCJ_A  = 6378245.0
	fenceGCJ_EE = 0.00669342162296594323
	fenceEarthR = 6371000.0
)

func fenceTransformLatRef(x, y float64) float64 {
	ret := -100.0 + 2.0*x + 3.0*y + 0.2*y*y + 0.1*x*y + 0.2*math.Sqrt(math.Abs(x))
	ret += ((20.0*math.Sin(6.0*x*math.Pi) + 20.0*math.Sin(2.0*x*math.Pi)) * 2.0) / 3.0
	ret += ((20.0*math.Sin(y*math.Pi) + 40.0*math.Sin((y/3.0)*math.Pi)) * 2.0) / 3.0
	ret += ((160.0*math.Sin((y/12.0)*math.Pi) + 320*math.Sin((y*math.Pi)/30.0)) * 2.0) / 3.0
	return ret
}

func fenceTransformLngRef(x, y float64) float64 {
	ret := 300.0 + x + 2.0*y + 0.1*x*x + 0.1*x*y + 0.1*math.Sqrt(math.Abs(x))
	ret += ((20.0*math.Sin(6.0*x*math.Pi) + 20.0*math.Sin(2.0*x*math.Pi)) * 2.0) / 3.0
	ret += ((20.0*math.Sin(x*math.Pi) + 40.0*math.Sin((x/3.0)*math.Pi)) * 2.0) / 3.0
	ret += ((150.0*math.Sin((x/12.0)*math.Pi) + 300.0*math.Sin((x/30.0)*math.Pi)) * 2.0) / 3.0
	return ret
}

func fenceGcjDeltaRef(lat, lng float64) (float64, float64) {
	dLat := fenceTransformLatRef(lng-105.0, lat-35.0)
	dLng := fenceTransformLngRef(lng-105.0, lat-35.0)
	radLat := (lat / 180.0) * math.Pi
	magic := math.Sin(radLat)
	magic = 1 - fenceGCJ_EE*magic*magic
	sqrtMagic := math.Sqrt(magic)
	dLat = (dLat * 180.0) / (((fenceGCJ_A * (1 - fenceGCJ_EE)) / (magic * sqrtMagic)) * math.Pi)
	dLng = (dLng * 180.0) / ((fenceGCJ_A / sqrtMagic) * math.Cos(radLat) * math.Pi)
	return dLat, dLng
}

func fenceWgs84ToGcj02Ref(lat, lng float64) (float64, float64) {
	dLat, dLng := fenceGcjDeltaRef(lat, lng)
	return lat + dLat, lng + dLng
}

func fenceGcj02ToWgs84Ref(lat, lng float64) (float64, float64) {
	wLat, wLng := lat, lng
	for i := 0; i < 8; i++ {
		gLat, gLng := fenceWgs84ToGcj02Ref(wLat, wLng)
		eLat, eLng := lat-gLat, lng-gLng
		wLat += eLat
		wLng += eLng
		if math.Abs(eLat) < 1e-9 && math.Abs(eLng) < 1e-9 {
			break
		}
	}
	return wLat, wLng
}

func fenceNorthAt(lat, lng, d float64) (float64, float64) {
	return lat + d/fenceEarthR*180/math.Pi, lng
}

func fencePointAtDistance(baseLat, baseLng, d float64) (float64, float64) {
	lat, lng := fenceNorthAt(baseLat, baseLng, d)
	for i := 0; i < 8; i++ {
		actual := HaversineMeters(baseLat, baseLng, lat, lng)
		diff := actual - d
		if math.Abs(diff) < 1e-8 {
			break
		}
		lat -= diff / (fenceEarthR * math.Pi / 180)
	}
	return lat, lng
}

func TestFenceCoordinateRoundTrip(t *testing.T) {
	// 复现案例中心（清理食堂 A-D9C8259F，WGS84）。
	const cLat, cLng = 25.511975, 119.045038
	gLat, gLng := fenceWgs84ToGcj02Ref(cLat, cLng)
	offset := HaversineMeters(cLat, cLng, gLat, gLng)
	t.Logf("WGS84(%.6f,%.6f) → GCJ-02(%.6f,%.6f)，偏移 %.1f 米", cLat, cLng, gLat, gLng, offset)
	if offset < 450 || offset > 700 {
		t.Fatalf("莆田区域 WGS84→GCJ-02 偏移应约 500–600 米，实际 %.1f 米", offset)
	}
	// 逆变换往返误差应亚米级（前端 amapGeo.js 使用 8 次迭代）。
	rLat, rLng := fenceGcj02ToWgs84Ref(gLat, gLng)
	if err := HaversineMeters(cLat, cLng, rLat, rLng); err > 0.05 {
		t.Fatalf("GCJ-02→WGS84 往返误差应 <0.05 米，实际 %.6f 米 (%.9f,%.9f)", err, rLat, rLng)
	}
	// 从 GCJ 输入出发往返。
	wLat, wLng := fenceGcj02ToWgs84Ref(25.512345, 119.044567)
	bLat, bLng := fenceWgs84ToGcj02Ref(wLat, wLng)
	if math.Abs(bLat-25.512345) > 1e-7 || math.Abs(bLng-119.044567) > 1e-7 {
		t.Fatalf("GCJ→WGS84→GCJ 往返误差过大: %.9f,%.9f", bLat-25.512345, bLng-119.044567)
	}
	// 若把 GCJ-02 数值直接当作 WGS84 提交给 WGS84 中心，距离会被放大到同一量级（仅说明量级，不断言历史点位）。
	direct := HaversineMeters(gLat, gLng, cLat, cLng)
	if math.Abs(direct-offset) > 0.01 {
		t.Fatalf("混用坐标系造成的距离偏差应等于坐标系偏移量级: direct=%.1f offset=%.1f", direct, offset)
	}

	// 服务端造点/测距工具往返：北/东偏移 100 米后 Haversine 应约 100 米。
	for _, north := range []float64{30, 90, 100, 180, 270, 500} {
		lat, lng := geoOffset(cLat, cLng, north, 0)
		if d := HaversineMeters(cLat, cLng, lat, lng); math.Abs(d-north) > 0.3 {
			t.Errorf("geoOffset 北移 %.0f 米后 Haversine 应为 %.0f±0.3，实际 %.3f", north, north, d)
		}
	}
	latE, lngE := geoOffset(cLat, cLng, 0, 120)
	if d := HaversineMeters(cLat, cLng, latE, lngE); math.Abs(d-120) > 0.3 {
		t.Errorf("geoOffset 东移 120 米后 Haversine 应约 120，实际 %.3f", d)
	}
}

// ============================================================================
// 单测：多围栏判定算法（独立 checkGeofence、命中/越界选择、平局、严格阈值）
// ============================================================================

func TestFenceEvaluateGeofencesUnit(t *testing.T) {
	const baseLat, baseLng = 25.5, 119.0
	// 用户位于基准点；A 在用户南 90 米（距 90，半径 30）；B 在用户北 180 米（距 180，半径 200）。
	aCenter := Fence{ID: "F-A", Name: "A点", RadiusM: 30}
	aCenter.Lat, aCenter.Lng = fenceNorthAt(baseLat, baseLng, -90)
	bCenter := Fence{ID: "F-B", Name: "B点", RadiusM: 200}
	bCenter.Lat, bCenter.Lng = fenceNorthAt(baseLat, baseLng, 180)

	// 1) A 距 90 半径 30，B 距 180 半径 200，精度 10 → 命中 B，回执使用 B 的半径/容差。
	e := evaluateGeofences(baseLat, baseLng, 10, []Fence{aCenter, bCenter})
	if !e.OK || e.Fence.ID != "F-B" || e.RadiusM != 200 {
		t.Fatalf("应命中 B（半径 200），实际 %+v", e)
	}
	if !fenceApprox(e.DistanceM, 180, 0.5) || !fenceApprox(e.ToleranceM, 5, 1e-9) || !fenceApprox(e.AllowedM, 205, 1e-9) {
		t.Fatalf("B 命中距离/容差/允许值不正确: %+v", e)
	}

	// 2) 把 B 距离改为 260 米，其余不变：两点均超出，必须拒绝且不套最大半径。
	b260 := bCenter
	b260.Lat, b260.Lng = fenceNorthAt(baseLat, baseLng, 260)
	e = evaluateGeofences(baseLat, baseLng, 10, []Fence{aCenter, b260})
	if e.OK || e.Reason != "out_of_range" {
		t.Fatalf("B 260 米应越界拒绝: %+v", e)
	}
	if e.Fence.ID != "F-A" || e.RadiusM != 30 {
		// A exceeded = 90-35=55；B exceeded = 260-205=55，平局按 ID 字典序 → F-A。
		t.Fatalf("平局应选 ID 字典序较小者 F-A（半径 30），实际 %+v", e)
	}
	if !fenceApprox(e.DistanceM, 90, 0.5) || !fenceApprox(e.ExceededM, 55, 0.7) || !fenceApprox(e.AllowedM, 35, 1e-9) {
		t.Fatalf("越界解释数值不正确: %+v", e)
	}
	// 交换 ID 后平局应选字典序较小者：两处完全同中心同半径，距离与 allowed 逐位相等，与列表顺序无关。
	same1 := Fence{ID: "F-B", Name: "甲", Lat: baseLat, Lng: baseLng, RadiusM: 30}
	same2 := Fence{ID: "F-A", Name: "乙", Lat: baseLat, Lng: baseLng, RadiusM: 30}
	userLat, userLng := fenceNorthAt(baseLat, baseLng, 90)
	e = evaluateGeofences(userLat, userLng, 10, []Fence{same1, same2})
	if e.OK || e.Fence.ID != "F-A" || e.RadiusM != 30 || !fenceApprox(e.DistanceM, 90, 0.5) || !fenceApprox(e.ExceededM, 55, 0.7) {
		t.Fatalf("平局按 ID 字典序应选 F-A（距 90、超出约 55），实际 %+v", e)
	}
	// 非平局：B 再远 2 米 → exceeded 57 > A 55，按离有效边界最近选 A。
	b262 := bCenter
	b262.Lat, b262.Lng = fenceNorthAt(baseLat, baseLng, 262)
	e = evaluateGeofences(baseLat, baseLng, 10, []Fence{aCenter, b262})
	if e.OK || e.Fence.ID != "F-A" || e.RadiusM != 30 || !fenceApprox(e.ExceededM, 55, 0.7) {
		t.Fatalf("应按最小 distance-allowed 选 A（超出约 55），实际 %+v", e)
	}

	// 3) 多处命中选距中心最近；平局按 ID 字典序。
	cNear := Fence{ID: "F-C", Name: "近", RadiusM: 100}
	cNear.Lat, cNear.Lng = baseLat, baseLng
	cFar := Fence{ID: "F-D", Name: "远", RadiusM: 100}
	cFar.Lat, cFar.Lng = fenceNorthAt(baseLat, baseLng, 20)
	e = evaluateGeofences(baseLat, baseLng, 10, []Fence{cFar, cNear})
	if !e.OK || e.Fence.ID != "F-C" || !fenceApprox(e.DistanceM, 0, 0.01) {
		t.Fatalf("多处命中应选最近中心 F-C: %+v", e)
	}
	eqLo := Fence{ID: "F-2", Name: "二", RadiusM: 100}
	eqLo.Lat, eqLo.Lng = fenceNorthAt(baseLat, baseLng, 15)
	eqHi := Fence{ID: "F-1", Name: "一", RadiusM: 100}
	eqHi.Lat, eqHi.Lng = fenceNorthAt(baseLat, baseLng, -15)
	e = evaluateGeofences(baseLat, baseLng, 10, []Fence{eqLo, eqHi})
	if !e.OK || e.Fence.ID != "F-1" {
		t.Fatalf("等距命中平局应按 ID 字典序选 F-1: %+v", e)
	}
	// 4) 全部未命中时按最小 exceeded（而非最小中心距离）解释。
	p1 := Fence{ID: "F-P", Name: "近小", RadiusM: 30}
	p1.Lat, p1.Lng = fenceNorthAt(baseLat, baseLng, 100) // 距 100，allowed 35，exceeded 65
	q1 := Fence{ID: "F-Q", Name: "远大", RadiusM: 250}
	q1.Lat, q1.Lng = fenceNorthAt(baseLat, baseLng, 300) // 距 300，allowed 255，exceeded 45
	e = evaluateGeofences(baseLat, baseLng, 10, []Fence{p1, q1})
	if e.OK || e.Fence.ID != "F-Q" || !fenceApprox(e.DistanceM, 300, 0.5) || !fenceApprox(e.ExceededM, 45, 0.7) {
		t.Fatalf("未命中应按最小 exceeded 选 Q（距 300、超出约 45），实际 %+v", e)
	}

	// 5) 边界严格：等于 allowed 通过、稍超拒绝、不按取整放行。
	for _, c := range []struct {
		name   string
		radius int
		acc    float64
		dist   float64
		ok     bool
		ex     float64
		tol    float64
		allow  float64
	}{
		{"精度12 等于边界 156（微内）", 150, 12, 156 - 1e-6, true, 0, 6, 156},
		{"精度12 稍超边界 1e-4 米", 150, 12, 156 + 1e-4, false, 1e-4, 6, 156},
		{"精度12 超 0.4 米不得取整放行", 150, 12, 156.4, false, 0.4, 6, 156},
		{"容差封顶 80 精度 169 米通过", 150, 80, 169, true, 0, 20, 170},
		{"容差封顶 80 精度 171 米拒绝", 150, 80, 171, false, 1, 20, 170},
		{"小半径 30 精度 80 容差封顶 15 米：44 米通过", 30, 80, 44, true, 0, 15, 45},
		{"小半径 30 精度 80：46 米拒绝", 30, 80, 46, false, 1, 15, 45},
	} {
		lat, lng := fencePointAtDistance(baseLat, baseLng, c.dist)
		v := evaluateGeofences(lat, lng, c.acc, []Fence{{ID: "F-BD", Name: "边界", Lat: baseLat, Lng: baseLng, RadiusM: c.radius}})
		if v.OK != c.ok {
			t.Errorf("%s: ok 期望 %v 实际 %v（%+v）", c.name, c.ok, v.OK, v)
		}
		if !v.OK && v.Reason != "out_of_range" {
			t.Errorf("%s: 越界原因应为 out_of_range，实际 %q", c.name, v.Reason)
		}
		if !fenceApprox(v.ToleranceM, c.tol, 1e-9) || !fenceApprox(v.AllowedM, c.allow, 1e-6) {
			t.Errorf("%s: 容差/允许值期望 %.2f/%.2f，实际 %.3f/%.3f", c.name, c.tol, c.allow, v.ToleranceM, v.AllowedM)
		}
		if !c.ok && !fenceApprox(v.ExceededM, c.ex, 0.06) {
			t.Errorf("%s: exceeded 期望约 %.4f，实际 %.4f", c.name, c.ex, v.ExceededM)
		}
	}
	// 半径 30、精度 80 时容差应为 15（不能套 20）。
	v := evaluateGeofences(baseLat, baseLng, 80, []Fence{{ID: "F-S", Name: "小", Lat: baseLat, Lng: baseLng, RadiusM: 30}})
	if !v.OK || !fenceApprox(v.ToleranceM, 15, 1e-9) || !fenceApprox(v.AllowedM, 45, 1e-9) {
		t.Errorf("小半径容差封顶错误: %+v", v)
	}

	// 6) 精度 [1,80]：0.9、80.1、NaN 拒绝；1 与 80 合格。
	for _, acc := range []float64{0.9, 80.1, math.NaN(), 0} {
		v := evaluateGeofences(baseLat, baseLng, acc, []Fence{aCenter, bCenter})
		if v.OK || v.Reason != "low_accuracy" {
			t.Errorf("精度 %v 应判 low_accuracy，实际 %+v", acc, v)
		}
		if v.Fence.ID != "F-A" || v.RadiusM != 30 || !fenceApprox(v.DistanceM, 90, 0.5) {
			t.Errorf("低精度应按最近中心 A 记录诊断信息: %+v", v)
		}
	}
	for _, acc := range []float64{1, 80} {
		// 基准点距两围栏中心分别为 90/180；B 半径 200 允许 180+min(acc/2,20,100)。
		v := evaluateGeofences(baseLat, baseLng, acc, []Fence{aCenter, bCenter})
		if !v.OK || v.Fence.ID != "F-B" {
			t.Errorf("精度 %.0f 应命中 B: %+v", acc, v)
		}
	}
	// 7) 非法坐标 / 空围栏。
	if v := evaluateGeofences(91, baseLng, 10, []Fence{aCenter}); v.Reason != "invalid" || v.OK {
		t.Errorf("纬度 91 应判 invalid: %+v", v)
	}
	if v := evaluateGeofences(baseLat, math.NaN(), 10, []Fence{aCenter}); v.Reason != "invalid" {
		t.Errorf("NaN 经度应判 invalid: %+v", v)
	}
	if v := evaluateGeofences(baseLat, baseLng, 10, nil); v.Reason != "invalid" {
		t.Errorf("无围栏应判 invalid: %+v", v)
	}

	// 8) 文案：保留距所选围栏中心与超出范围两个数值。
	msg := geoOutOfRangeMessage("in", geoEvaluation{Fence: Fence{ID: "F-B", Name: "食堂北门"}, RadiusM: 200, DistanceM: 676.4, ToleranceM: 10, AllowedM: 210, ExceededM: 466.4})
	for _, want := range []string{"食堂北门", "距食堂北门中心 676 米", "超出范围约 466 米"} {
		if !strings.Contains(msg, want) {
			t.Errorf("越界文案缺少 %q: %s", want, msg)
		}
	}
}
