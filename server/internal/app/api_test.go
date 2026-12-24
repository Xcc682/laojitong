package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
)

// 集成测试使用真实的 PostgreSQL 与 Redis：
//   - 数据库：LJT_TEST_DATABASE_URL，默认 postgres://laoji:laoji_local@127.0.0.1:55432/laoji_test?sslmode=disable
//   - Redis ：默认 127.0.0.1:56379 的 db 1，键前缀 ljt-test:
// 每个测试开始前重建 public schema 并重新写入演示种子，测试之间互不影响。
// 若数据库或 Redis 不可达，集成测试会 t.Skip（纯逻辑单测仍在 calc_test.go 中独立运行）。

type testEnv struct {
	t      *testing.T
	app    *App
	srv    *httptest.Server
	loc    *time.Location
	tokens map[string]string
}

type hresp struct {
	Status int
	Body   map[string]any
	Raw    []byte
	Header http.Header
}

type reqOpt func(*http.Request)

func withKey(k string) reqOpt {
	return func(r *http.Request) { r.Header.Set("Idempotency-Key", k) }
}
func noKey() reqOpt { return func(r *http.Request) { r.Header.Del("Idempotency-Key") } }

// 以下测试辅助头仅在 reqOpts 内处理，不会发送到服务端：
// withGeo 覆盖定位；noGeo 不带定位字段；withDevice 指定设备标识；noDevice 不发送设备标识。
func withGeo(lat, lng, acc float64) reqOpt {
	return func(r *http.Request) {
		r.Header.Set("X-Test-Geo", strconv.FormatFloat(lat, 'f', -1, 64)+","+strconv.FormatFloat(lng, 'f', -1, 64)+","+strconv.FormatFloat(acc, 'f', -1, 64))
	}
}
func noGeo() reqOpt               { return func(r *http.Request) { r.Header.Set("X-Test-No-Geo", "1") } }
func withDevice(id string) reqOpt { return func(r *http.Request) { r.Header.Set("X-Device-Id", id) } }
func noDevice() reqOpt            { return func(r *http.Request) { r.Header.Set("X-Test-No-Device", "1") } }

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	cfg, err := LoadConfig()
	if err != nil {
		t.Fatalf("加载配置失败: %v", err)
	}
	dbURL := os.Getenv("LJT_TEST_DATABASE_URL")
	if dbURL == "" {
		dbURL = "postgres://laoji:laoji_local@127.0.0.1:55432/laoji_test?sslmode=disable"
	}
	u, err := url.Parse(dbURL)
	if err != nil || strings.Trim(u.Path, "/") == "" {
		t.Fatalf("LJT_TEST_DATABASE_URL 无法解析: %q", dbURL)
	}
	dbName := strings.Trim(u.Path, "/")
	adminURL := *u
	adminURL.Path = "/postgres"
	ctx := context.Background()

	admin, err := pgx.Connect(ctx, adminURL.String())
	if err != nil {
		t.Skipf("PostgreSQL 不可用，跳过集成测试: %v", err)
	}
	var exists bool
	if err := admin.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pg_database WHERE datname=$1)`, dbName).Scan(&exists); err != nil {
		admin.Close(ctx)
		t.Fatalf("查询数据库失败: %v", err)
	}
	if !exists {
		if _, err := admin.Exec(ctx, `CREATE DATABASE `+pgx.Identifier{dbName}.Sanitize()); err != nil {
			admin.Close(ctx)
			t.Fatalf("创建测试数据库 %s 失败: %v", dbName, err)
		}
	}
	admin.Close(ctx)

	pool, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		t.Skipf("连接测试数据库失败: %v", err)
	}
	t.Cleanup(pool.Close)
	if _, err := pool.Exec(ctx, `DROP SCHEMA public CASCADE; CREATE SCHEMA public;`); err != nil {
		t.Fatalf("重置测试数据库 schema 失败: %v", err)
	}
	if err := ensureSchema(ctx, pool); err != nil {
		t.Fatalf("建表失败: %v", err)
	}

	rdb := redis.NewClient(&redis.Options{Addr: cfg.RedisAddr, Password: cfg.RedisPassword, DB: 1, DialTimeout: 800 * time.Millisecond})
	if err := rdb.Ping(ctx).Err(); err != nil {
		rdb.Close()
		t.Skipf("Redis 不可用，跳过集成测试: %v", err)
	}
	t.Cleanup(func() { _ = rdb.Close() })
	_ = flushTestKeys(ctx, rdb, "ljt-test:")

	cfg.RedisDB = 1
	cfg.RedisPrefix = "ljt-test:"
	cfg.CodeTTL = 60 * time.Second
	cfg.CodeWindow = 15 * time.Minute
	cfg.OpenBeforeStart = 15 * time.Minute
	cfg.MaxCodeFailures = 5
	cfg.CodeLockTTL = 60 * time.Second
	cfg.SeedNow = nil

	a := &App{Cfg: cfg, DB: pool, RDB: rdb, Loc: cfg.Location}
	if _, err := a.SeedIfEmpty(ctx); err != nil {
		t.Fatalf("写入种子失败: %v", err)
	}
	srv := httptest.NewServer(a.Router())
	t.Cleanup(srv.Close)
	return &testEnv{t: t, app: a, srv: srv, loc: cfg.Location, tokens: map[string]string{}}
}

func flushTestKeys(ctx context.Context, rdb *redis.Client, pattern string) error {
	var cursor uint64
	for {
		keys, next, err := rdb.Scan(ctx, cursor, pattern+"*", 200).Result()
		if err != nil {
			return err
		}
		if len(keys) > 0 {
			if err := rdb.Del(ctx, keys...).Err(); err != nil {
				return err
			}
		}
		if next == 0 {
			return nil
		}
		cursor = next
	}
}

func (e *testEnv) reqOpts(method, path, token string, body any, opts ...reqOpt) hresp {
	e.t.Helper()
	probe := &http.Request{Header: http.Header{}}
	for _, o := range opts {
		o(probe)
	}
	geoOverride := strings.TrimSpace(probe.Header.Get("X-Test-Geo"))
	skipGeo := probe.Header.Get("X-Test-No-Geo") != ""
	skipDev := probe.Header.Get("X-Test-No-Device") != ""
	// 旧用例未显式带定位/设备时，默认补上活动中心附近的有效定位与按令牌区分的设备标识；
	// 新用例可用 withGeo/noGeo/withDevice/noDevice 精确控制。
	if body != nil && strings.HasSuffix(path, "/attendance") && !skipGeo {
		if m, ok := body.(map[string]any); ok {
			cp := make(map[string]any, len(m)+3)
			for k, v := range m {
				cp[k] = v
			}
			if _, has := cp["lat"]; !has {
				g := seedVenueGeo["A-LIVE1"]
				lat, lng, acc := g.Lat, g.Lng, 12.0
				if geoOverride != "" {
					ps := strings.Split(geoOverride, ",")
					if len(ps) == 3 {
						lat, _ = strconv.ParseFloat(ps[0], 64)
						lng, _ = strconv.ParseFloat(ps[1], 64)
						acc, _ = strconv.ParseFloat(ps[2], 64)
					}
				}
				cp["lat"], cp["lng"], cp["accuracy"] = lat, lng, acc
			}
			body = cp
		}
	}
	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			e.t.Fatalf("marshal body: %v", err)
		}
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, e.srv.URL+"/api/v1"+path, rdr)
	if err != nil {
		e.t.Fatalf("new request: %v", err)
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
	if strings.HasSuffix(path, "/attendance") && !skipDev {
		req.Header.Set("X-Device-Id", "dev-"+sha256hex(token)[:16])
	}
	for _, o := range opts {
		o(req)
	}
	req.Header.Del("X-Test-Geo")
	req.Header.Del("X-Test-No-Geo")
	req.Header.Del("X-Test-No-Device")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatalf("%s %s 请求失败: %v", method, path, err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	out := hresp{Status: res.StatusCode, Raw: raw, Header: res.Header}
	if strings.Contains(res.Header.Get("Content-Type"), "json") {
		_ = json.Unmarshal(raw, &out.Body)
	}
	return out
}

func (e *testEnv) req(method, path, token string, body any, opts ...reqOpt) hresp {
	return e.reqOpts(method, path, token, body, opts...)
}

// ok 断言 200 并返回 JSON。
func (e *testEnv) ok(method, path, token string, body any, opts ...reqOpt) map[string]any {
	e.t.Helper()
	r := e.req(method, path, token, body, opts...)
	if r.Status != http.StatusOK {
		e.t.Fatalf("%s %s 期望 200，实际 %d: %s", method, path, r.Status, string(r.Raw))
	}
	return r.Body
}

// fail 断言错误状态码并返回错误体；code 非空时同时校验错误码。
func (e *testEnv) fail(method, path, token string, body any, wantStatus int, wantCode string, opts ...reqOpt) map[string]any {
	e.t.Helper()
	r := e.req(method, path, token, body, opts...)
	if r.Status != wantStatus {
		e.t.Fatalf("%s %s 期望 %d，实际 %d: %s", method, path, wantStatus, r.Status, string(r.Raw))
	}
	if wantCode != "" && str(r.Body["code"]) != wantCode {
		e.t.Fatalf("%s %s 期望错误码 %s，实际 %v: %s", method, path, wantCode, r.Body["code"], string(r.Raw))
	}
	if str(r.Body["message"]) == "" {
		e.t.Fatalf("%s %s 错误响应缺少 message: %s", method, path, string(r.Raw))
	}
	return r.Body
}

func (e *testEnv) login(account string) string {
	if tok, ok := e.tokens[account]; ok {
		return tok
	}
	e.t.Helper()
	r := e.req(http.MethodPost, "/sessions", "", map[string]any{"account": account, "password": "demo123"})
	if r.Status != http.StatusOK {
		e.t.Fatalf("登录 %s 失败: %d %s", account, r.Status, string(r.Raw))
	}
	tok := str(r.Body["token"])
	if tok == "" {
		e.t.Fatalf("登录 %s 未返回 token", account)
	}
	e.tokens[account] = tok
	return tok
}

func (e *testEnv) state(token string) map[string]any {
	e.t.Helper()
	return e.ok(http.MethodGet, "/state", token, nil)
}

func (e *testEnv) exec(sql string, args ...any) {
	e.t.Helper()
	if _, err := e.app.DB.Exec(context.Background(), sql, args...); err != nil {
		e.t.Fatalf("执行 SQL 失败: %v\nSQL: %s", err, sql)
	}
}

func (e *testEnv) now() time.Time { return time.Now().In(e.loc) }

func (e *testEnv) iso(t time.Time) string { return t.In(e.loc).Format(time.RFC3339) }

// dayAt 返回相对今天的第 offset 天 hh:mm（Asia/Shanghai）。
func (e *testEnv) dayAt(offset, h, m int) time.Time {
	n := e.now()
	d := n.AddDate(0, 0, offset)
	return time.Date(d.Year(), d.Month(), d.Day(), h, m, 0, 0, e.loc)
}

// activityBody 构造一个可发布的完整活动请求体（默认明天 10:00–12:00，截止=开始）。
func (e *testEnv) activityBody(title string, cap int) map[string]any {
	start := e.dayAt(1, 10, 0)
	end := e.dayAt(1, 12, 0)
	g := seedVenueGeo["A-LIVE1"]
	return map[string]any{
		"title": title, "campus": "紫霄校区", "place": "测试集合点", "task": "完成测试区域清扫", "standard": "分区验收合格",
		"notes": "集成测试活动", "capacity": cap, "start_at": e.iso(start), "end_at": e.iso(end), "deadline": e.iso(start), "publish": true,
		"geo_lat": g.Lat, "geo_lng": g.Lng, "geo_radius_m": g.RadiusM,
	}
}

// createActivity 由带队人创建并发布活动，返回 id 与 version。
func (e *testEnv) createActivity(hostTok string, body map[string]any) (string, int) {
	e.t.Helper()
	r := e.ok(http.MethodPost, "/activities", hostTok, body)
	return str(r["id"]), num(r["version"])
}

func num(v any) int {
	if f, ok := v.(float64); ok {
		return int(f)
	}
	return 0
}

func str(v any) string {
	s, _ := v.(string)
	return s
}

func findActivity(t *testing.T, st map[string]any, id string) map[string]any {
	t.Helper()
	for _, a := range st["activities"].([]any) {
		m := a.(map[string]any)
		if str(m["id"]) == id {
			return m
		}
	}
	t.Fatalf("state 中未找到活动 %s", id)
	return nil
}

func findRecord(t *testing.T, st map[string]any, id string) map[string]any {
	t.Helper()
	for _, a := range st["records"].([]any) {
		m := a.(map[string]any)
		if str(m["id"]) == id {
			return m
		}
	}
	var ids []string
	for _, a := range st["records"].([]any) {
		m := a.(map[string]any)
		ids = append(ids, str(m["id"])+"/"+str(m["student_id"])+"/"+str(m["status"]))
	}
	t.Fatalf("state 中未找到记录 %s（现有: %v）", id, ids)
	return nil
}

func findStudent(t *testing.T, st map[string]any, id string) map[string]any {
	t.Helper()
	for _, a := range st["students"].([]any) {
		m := a.(map[string]any)
		if str(m["id"]) == id {
			return m
		}
	}
	t.Fatalf("state 中未找到学生 %s", id)
	return nil
}

func recordsOf(st map[string]any, activityID string) []map[string]any {
	var out []map[string]any
	for _, a := range st["records"].([]any) {
		m := a.(map[string]any)
		if str(m["activity_id"]) == activityID {
			out = append(out, m)
		}
	}
	return out
}

func recordOfStudent(t *testing.T, st map[string]any, activityID, studentID string) map[string]any {
	t.Helper()
	for _, r := range recordsOf(st, activityID) {
		if str(r["student_id"]) == studentID {
			return r
		}
	}
	t.Fatalf("未找到学生 %s 在活动 %s 的记录", studentID, activityID)
	return nil
}

// ---- 用例 ----

func TestHealthAndAuth(t *testing.T) {
	e := newTestEnv(t)
	r := e.req(http.MethodGet, "/health", "", nil)
	if r.Status != 200 || r.Body["ok"] != true || r.Body["pg"] != "ok" || r.Body["redis"] != "ok" {
		t.Fatalf("健康检查异常: %d %s", r.Status, string(r.Raw))
	}
	// 未登录
	e.fail(http.MethodGet, "/state", "", nil, 401, "UNAUTHENTICATED")
	e.fail(http.MethodGet, "/state", "bogus-token", nil, 401, "UNAUTHENTICATED")
	e.fail(http.MethodPost, "/sessions", "", map[string]any{"account": "host", "password": "bad"}, 401, "BAD_CREDENTIALS")
	e.fail(http.MethodPost, "/sessions", "", map[string]any{"account": "nobody", "password": "demo123"}, 401, "BAD_CREDENTIALS")
	e.fail(http.MethodPost, "/sessions", "", map[string]any{"account": "", "password": ""}, 422, "VALIDATION_ERROR")
	// 四个约定演示账号均可登录，角色正确
	for acct, role := range map[string]string{"host": "host", "audit": "audit", "stu1": "student", "stu2": "student"} {
		tok := e.login(acct)
		me := e.ok(http.MethodGet, "/me", tok, nil)
		u := me["user"].(map[string]any)
		if str(u["role"]) != role {
			t.Errorf("%s 角色应为 %s，实际 %s", acct, role, u["role"])
		}
		if num(me["rule"].(map[string]any)["target_minutes"]) != 480 || str(me["rule"].(map[string]any)["rule_version"]) != "DEMO-1" {
			t.Errorf("规则信息不正确: %v", me["rule"])
		}
	}
	// 不存在的接口返回 JSON 404
	r = e.req(http.MethodGet, "/nope", e.login("host"), nil)
	if r.Status != 404 || str(r.Body["code"]) != "NOT_FOUND" {
		t.Errorf("未知接口应返回 404 JSON，实际 %d %s", r.Status, string(r.Raw))
	}
}

func TestSeedStateByRole(t *testing.T) {
	e := newTestEnv(t)
	host, audit, stu1, stu2 := e.login("host"), e.login("audit"), e.login("stu1"), e.login("stu2")

	hs, as, s1, s2 := e.state(host), e.state(audit), e.state(stu1), e.state(stu2)
	// 响应格式
	for _, st := range []map[string]any{hs, as, s1, s2} {
		for _, k := range []string{"user", "server_time", "activities", "records", "students"} {
			if _, ok := st[k]; !ok {
				t.Fatalf("state 缺少字段 %s", k)
			}
		}
	}
	if str(s1["user"].(map[string]any)["class_name"]) != "24会计1班" {
		t.Errorf("stu1 班级错误: %v", s1["user"])
	}

	// 六场必含的未来可报名活动 + 一场正在签到
	required := []string{"渭庄社区清扫", "校园花圃养护", "图书馆书架整理", "操场清洁", "食堂志愿服务", "自行车整理"}
	titles := map[string]bool{}
	liveCount, publishedFuture := 0, 0
	for _, a := range s1["activities"].([]any) {
		m := a.(map[string]any)
		titles[str(m["title"])] = true
		if str(m["status"]) == "in" {
			liveCount++
		}
		if str(m["status"]) == "published" {
			publishedFuture++
		}
	}
	for _, want := range required {
		if !titles[want] {
			t.Errorf("学生端缺少样本活动「%s」", want)
		}
	}
	if liveCount != 1 {
		t.Errorf("应有 1 场正在签到，实际 %d", liveCount)
	}
	if publishedFuture < 6 {
		t.Errorf("未来可报名活动应至少 6 场，实际 %d", publishedFuture)
	}
	// 学生看不到草稿；带队人能看到自己的草稿与全部自有活动
	for _, a := range s1["activities"].([]any) {
		if str(a.(map[string]any)["status"]) == "draft" {
			t.Error("学生不应看到草稿活动")
		}
	}
	hasDraft := false
	for _, a := range hs["activities"].([]any) {
		m := a.(map[string]any)
		if str(m["id"]) == "A-DRAFT1" {
			hasDraft = true
		}
		if str(m["owner_id"]) != "U-HOST" {
			t.Errorf("带队人不应看到他人活动: %v", m["id"])
		}
	}
	if !hasDraft {
		t.Error("带队人应能看到自己的草稿活动")
	}
	// 学生只看到本人记录与本人学生行
	if len(s1["records"].([]any)) != 3 {
		t.Errorf("stu1 应只有 3 条记录，实际 %d", len(s1["records"].([]any)))
	}
	if len(s1["students"].([]any)) != 1 || str(s1["students"].([]any)[0].(map[string]any)["id"]) != "U-STU1" {
		t.Errorf("学生端 students 应只含本人: %v", s1["students"])
	}
	if num(findStudent(t, s1, "U-STU1")["minutes"]) != 222 {
		t.Errorf("stu1 初始应为 222 分钟，实际 %v", findStudent(t, s1, "U-STU1")["minutes"])
	}
	// stu2：375 分钟 + 缺签退历史
	st2 := findStudent(t, s2, "U-STU2")
	if num(st2["minutes"]) != 375 || str(st2["credit"]) != "below" {
		t.Errorf("stu2 初始应为 375 分钟 below，实际 %v", st2)
	}
	b01 := recordOfStudent(t, s2, "A-B01", "U-STU2")
	if str(b01["status"]) != "exception" || b01["out_at"] != nil || str(b01["completion"]) != "done" || num(b01["suggested"]) != 0 {
		t.Errorf("stu2 的 A-B01 记录不符合种子预期: %v", b01)
	}
	if str(b01["in_at"]) != e.iso(e.dayAt(-1, 13, 55).Add(10*time.Second)) {
		t.Errorf("stu2 的 A-B01 签到时间应为昨天 13:55:10，实际 %v", b01["in_at"])
	}
	if str(b01["anomaly"]) != "缺签退" || len(b01["history"].([]any)) < 3 {
		t.Errorf("stu2 的 A-B01 记录异常/历史不符合预期: %v", b01)
	}
	// 审核人：本院 38 名在册学生（含零记录与 25电商1班 30 人），且看不到机电学院
	if n := len(as["students"].([]any)); n != 38 {
		t.Errorf("审核人应看到本院 38 名学生，实际 %d", n)
	}
	for _, s := range as["students"].([]any) {
		if strings.HasPrefix(str(s.(map[string]any)["id"]), "U-D") {
			t.Error("审核人不应看到机电学院学生")
		}
	}
	// 组 C：25电商1班 27 正常待认定 + 3 异常
	cRecs := recordsOf(as, "A-C01")
	if len(cRecs) != 30 {
		t.Fatalf("组 C 应有 30 条记录，实际 %d", len(cRecs))
	}
	ready, exc, anomalies := 0, 0, map[string]int{}
	for _, r := range cRecs {
		switch str(r["status"]) {
		case "ready":
			ready++
			if num(r["suggested"]) != 120 {
				t.Errorf("组 C 正常记录建议分钟应为 120，实际 %v", r["suggested"])
			}
		case "exception":
			exc++
			anomalies[str(r["anomaly"])]++
		default:
			t.Errorf("组 C 记录状态异常: %v", r["status"])
		}
	}
	if ready != 27 || exc != 3 || anomalies["缺签退"] != 1 || anomalies["缺签到和签退"] != 1 || anomalies["未完成任务"] != 1 {
		t.Errorf("组 C 分布错误: ready=%d exc=%d anomalies=%v", ready, exc, anomalies)
	}
	// 已撤销活动：s02 可见原因且未占名额
	can := findActivity(t, s2, "A-CAN1")
	if str(can["status"]) != "cancelled" || str(can["reason"]) == "" || can["joined"] != false || num(can["count"]) != 0 {
		t.Errorf("已撤销活动展示不正确: %v", can)
	}
	// 审核人看不到机电学院的活动与记录
	for _, a := range as["activities"].([]any) {
		if str(a.(map[string]any)["college_id"]) != "COL-MGMT" {
			t.Errorf("审核人看到了其他学院活动: %v", a)
		}
	}
	for _, r := range as["records"].([]any) {
		if strings.HasPrefix(str(r.(map[string]any)["id"]), "R-") && strings.HasPrefix(str(r.(map[string]any)["student_id"]), "U-D") {
			t.Errorf("审核人看到了其他学院记录: %v", r)
		}
	}
	// 历史学期数据不进入当前 state（s05 上学期已授分，本学期为 0）
	s05 := findStudent(t, as, "U-S05")
	if num(s05["minutes"]) != 0 || str(s05["credit"]) != "below" {
		t.Errorf("s05 本学期应为 0 分钟 below（上学期成绩不串学期）: %v", s05)
	}
	// 跨院账号：host2 只见自有活动；d01 只见机电学院活动
	host2, d01 := e.login("host2"), e.login("d01")
	h2 := e.state(host2)
	if len(h2["activities"].([]any)) != 1 || str(h2["activities"].([]any)[0].(map[string]any)["id"]) != "A-D01" {
		t.Errorf("host2 应只见 A-D01: %v", h2["activities"])
	}
	d1 := e.state(d01)
	for _, a := range d1["activities"].([]any) {
		if str(a.(map[string]any)["college_id"]) != "COL-MECH" {
			t.Error("d01 看到了其他学院活动")
		}
	}
	// 审核人导出包含空班与零记录学生
	rep := e.ok(http.MethodGet, "/reports/terms?format=json", audit, nil)
	rows := rep["rows"].([]any)
	if len(rows) != 4 {
		t.Fatalf("学期汇总应有 4 个班级，实际 %d", len(rows))
	}
	byClass := map[string]map[string]any{}
	for _, r := range rows {
		m := r.(map[string]any)
		byClass[str(m["class_name"])] = m
	}
	if num(byClass["24工商1班"]["roster"]) != 0 || str(byClass["24工商1班"]["rate"]) != "—" {
		t.Errorf("空班应显示 0 人与 —: %v", byClass["24工商1班"])
	}
	if num(byClass["24会计1班"]["roster"]) != 6 || num(byClass["24会计1班"]["minutes_total"]) != 717 || str(byClass["24会计1班"]["rate"]) != "0.0%" {
		t.Errorf("24会计1班汇总不符: %v", byClass["24会计1班"])
	}
	if num(byClass["25电商1班"]["roster"]) != 30 || num(byClass["25电商1班"]["minutes_total"]) != 0 {
		t.Errorf("25电商1班汇总不符: %v", byClass["25电商1班"])
	}
	_ = stu1
	_ = audit
}

func TestActivityLifecycleAndValidation(t *testing.T) {
	e := newTestEnv(t)
	host, host2, stu1 := e.login("host"), e.login("host2"), e.login("stu1")

	// 发布必填与字段定位
	bad := []struct {
		mutate func(map[string]any)
		field  string
	}{
		{func(b map[string]any) { b["task"] = "" }, "task"},
		{func(b map[string]any) { b["standard"] = "" }, "standard"},
		{func(b map[string]any) { b["title"] = "短" }, "title"},
		{func(b map[string]any) { b["title"] = strings.Repeat("长", 41) }, "title"},
		{func(b map[string]any) { b["capacity"] = 0 }, "capacity"},
		{func(b map[string]any) { b["capacity"] = 501 }, "capacity"},
		{func(b map[string]any) { b["campus"] = "" }, "campus"},
		{func(b map[string]any) { b["place"] = "" }, "place"},
		{func(b map[string]any) { b["start_at"] = "" }, "start_at"},
		{func(b map[string]any) { b["end_at"] = "" }, "end_at"},
		{func(b map[string]any) { b["deadline"] = "" }, "deadline"},
		{func(b map[string]any) {
			end := e.dayAt(1, 11, 0)
			b["end_at"] = e.iso(end)
			b["start_at"] = e.iso(end) // 开始==结束
		}, "end_at"},
		{func(b map[string]any) { b["deadline"] = e.iso(e.dayAt(1, 11, 0)) }, "deadline"},
		{func(b map[string]any) { b["end_at"] = e.iso(e.dayAt(2, 12, 0)) }, "end_at"}, // 跨日
		{func(b map[string]any) {
			b["deadline"] = e.iso(e.dayAt(-1, 10, 0))
			b["start_at"] = e.iso(e.dayAt(-1, 12, 0))
			b["end_at"] = e.iso(e.dayAt(-1, 14, 0))
		}, "deadline"}, // 截止已过
		{func(b map[string]any) { b["start_at"] = "not-a-time" }, "start_at"},
	}
	for i, c := range bad {
		body := e.activityBody("校验测试活动", 10)
		c.mutate(body)
		r := e.req(http.MethodPost, "/activities", host, body)
		if r.Status != 422 || str(r.Body["code"]) != "VALIDATION_ERROR" || str(r.Body["field"]) != c.field {
			t.Errorf("用例 %d 期望 422 field=%s，实际 %d field=%v msg=%v", i, c.field, r.Status, r.Body["field"], r.Body["message"])
		}
	}
	// 非带队人不能创建；缺少幂等键拒绝
	e.fail(http.MethodPost, "/activities", stu1, e.activityBody("学生不能创建", 10), 403, "FORBIDDEN")
	e.fail(http.MethodPost, "/activities", host, e.activityBody("缺少幂等键", 10), 422, "VALIDATION_ERROR", noKey())

	// 草稿可不完整；发布校验失败时草稿仍在
	r := e.ok(http.MethodPost, "/activities", host, map[string]any{"title": "草稿活动", "campus": "紫霄校区", "publish": false})
	id := str(r["id"])
	v := num(r["version"])
	draft := findActivity(t, e.state(host), id)
	if str(draft["status"]) != "draft" || draft["start_at"] != nil || num(draft["capacity"]) != 0 {
		t.Fatalf("草稿字段不符合预期: %v", draft)
	}
	// 草稿直接发布（未填必填项）→ 422，草稿仍在
	e.fail(http.MethodPatch, "/activities/"+id, host, map[string]any{"publish": true, "version": v}, 422, "VALIDATION_ERROR")
	if st := findActivity(t, e.state(host), id); str(st["status"]) != "draft" || num(st["version"]) != v {
		t.Fatalf("发布校验失败不应改变草稿: %v", st)
	}
	// 完善字段后发布（PATCH 带 publish=true）
	body := e.activityBody("草稿完善后发布", 8)
	body["publish"] = true
	body["version"] = v
	r = e.ok(http.MethodPatch, "/activities/"+id, host, body)
	v = num(r["version"])
	act := findActivity(t, e.state(host), id)
	if str(act["status"]) != "published" || v != 2 {
		t.Fatalf("草稿应已发布且版本+1: %v v=%d", act, v)
	}
	// 学生端刷新即可见同一编号
	if st := findActivity(t, e.state(stu1), id); str(st["title"]) != "草稿完善后发布" || num(st["capacity"]) != 8 {
		t.Errorf("学生端未看到刚发布的活动: %v", st)
	}
	// 旧版本冲突
	e.fail(http.MethodPatch, "/activities/"+id, host, map[string]any{"notes": "旧版本", "version": 1}, 409, "STALE_VERSION")
	// 发布后备注可改，影响履约字段锁定
	r = e.ok(http.MethodPatch, "/activities/"+id, host, map[string]any{"notes": "补充：请自带水杯", "version": v})
	v = num(r["version"])
	if v != 3 {
		t.Errorf("修改备注后版本应为 3，实际 %d", v)
	}
	for _, tc := range []struct {
		field string
		val   any
	}{{"title", "改名活动"}, {"capacity", 9}, {"start_at", e.iso(e.dayAt(1, 9, 0))}, {"task", "换任务"}} {
		r := e.req(http.MethodPatch, "/activities/"+id, host, map[string]any{tc.field: tc.val, "version": v})
		if r.Status != 409 || str(r.Body["code"]) != "FIELD_LOCKED" || str(r.Body["field"]) != tc.field {
			t.Errorf("已发布活动修改 %s 应被锁定，实际 %d %v", tc.field, r.Status, r.Body)
		}
	}
	// 其他带队人不能操作（隐藏为 404）
	e.fail(http.MethodPatch, "/activities/"+id, host2, map[string]any{"notes": "越权", "version": v}, 404, "NOT_FOUND")
	e.fail(http.MethodPost, "/activities/"+id+"/actions", host2, map[string]any{"action": "cancel", "reason": "越权", "version": v}, 404, "NOT_FOUND")

	// 学生报名后撤销：名额释放、原因可见、原名单保留（enrollment_state=cancelled）、之后不能再报
	e.ok(http.MethodPut, "/activities/"+id+"/enrollment", stu1, map[string]any{"active": true})
	if a := findActivity(t, e.state(stu1), id); num(a["count"]) != 1 || a["joined"] != true {
		t.Fatalf("报名后计数应为 1: %v", a)
	}
	e.fail(http.MethodPost, "/activities/"+id+"/actions", host, map[string]any{"action": "cancel", "reason": "", "version": v}, 422, "VALIDATION_ERROR")
	r = e.ok(http.MethodPost, "/activities/"+id+"/actions", host, map[string]any{"action": "cancel", "reason": "场地临时维修", "version": v})
	v = num(r["version"])
	after := findActivity(t, e.state(stu1), id)
	if str(after["status"]) != "cancelled" || str(after["reason"]) != "场地临时维修" || num(after["count"]) != 0 || after["joined"] != false || str(after["enrollment_state"]) != "cancelled" {
		t.Errorf("撤销后活动展示不正确: %v", after)
	}
	if len(recordsOf(e.state(stu1), id)) != 0 {
		t.Error("撤销活动不应保留记录")
	}
	e.fail(http.MethodPut, "/activities/"+id+"/enrollment", stu1, map[string]any{"active": true}, 409, "INVALID_STATE")
	// 已撤销不能再撤销/开场/结束
	e.fail(http.MethodPost, "/activities/"+id+"/actions", host, map[string]any{"action": "open", "version": v}, 409, "INVALID_STATE")
	e.fail(http.MethodPost, "/activities/"+id+"/actions", host, map[string]any{"action": "close", "reason": "x", "version": v}, 409, "INVALID_STATE")
	e.fail(http.MethodPost, "/activities/"+id+"/actions", host, map[string]any{"action": "publish", "version": v}, 409, "INVALID_STATE")
}

func TestEnrollmentRulesAndIdempotency(t *testing.T) {
	e := newTestEnv(t)
	host, c01, s01, s02, stu1 := e.login("host"), e.login("c01"), e.login("s01"), e.login("s02"), e.login("stu1")

	// 重复报名幂等：同一请求键重放返回同一回执；不同键重复报名也只占一个名额
	k := newToken()
	r1 := e.ok(http.MethodPut, "/activities/A-101/enrollment", c01, map[string]any{"active": true}, withKey(k))
	r2 := e.req(http.MethodPut, "/activities/A-101/enrollment", c01, map[string]any{"active": true}, withKey(k))
	if r2.Status != 200 || r2.Header.Get("Idempotent-Replayed") != "true" || str(r2.Body["id"]) != str(r1["id"]) {
		t.Errorf("同键重放应返回同一回执: %d %v %s", r2.Status, r2.Body, r2.Header.Get("Idempotent-Replayed"))
	}
	r3 := e.ok(http.MethodPut, "/activities/A-101/enrollment", c01, map[string]any{"active": true})
	if r3["already"] != true || str(r3["id"]) != str(r1["id"]) || num(r3["count"]) != 1 {
		t.Errorf("重复报名应幂等: %v", r3)
	}
	// 同键不同请求体 → 拒绝复用
	e.fail(http.MethodPut, "/activities/A-101/enrollment", c01, map[string]any{"active": false}, 409, "IDEMPOTENCY_KEY_REUSED", withKey(k))
	// 名额只减一
	if a := findActivity(t, e.state(stu1), "A-101"); num(a["count"]) != 1 {
		t.Errorf("A-101 名额应只减一，实际 %d", a["count"])
	}

	// 时段边界：c01 已报 A-108（d+3 14:00–16:00）
	// 15:00–17:00 交叠 → 拒绝并定位原活动
	conf := e.fail(http.MethodPut, "/activities/A-110/enrollment", c01, map[string]any{"active": true}, 409, "TIME_CONFLICT")
	cf := conf["conflict"].(map[string]any)
	if str(cf["activity_id"]) != "A-108" || str(cf["title"]) != "档案室整理" || str(cf["overlap_start"]) != e.iso(e.dayAt(3, 15, 0)) || str(cf["overlap_end"]) != e.iso(e.dayAt(3, 16, 0)) {
		t.Errorf("冲突信息不完整: %v", cf)
	}
	if !strings.Contains(str(conf["message"]), "档案室整理") || !strings.Contains(str(conf["message"]), "15:00–16:00") {
		t.Errorf("冲突提示应包含活动名与重叠时段: %v", conf["message"])
	}
	// 16:00–17:00 首尾相接 → 允许
	r := e.ok(http.MethodPut, "/activities/A-109/enrollment", c01, map[string]any{"active": true})
	enrollID := str(r["id"])
	// 退出两次：只释放一次
	r = e.ok(http.MethodPut, "/activities/A-109/enrollment", c01, map[string]any{"active": false})
	if r["already"] != false || num(r["count"]) != 0 || r["joined"] != false {
		t.Errorf("首次退出口径不正确: %v", r)
	}
	r = e.ok(http.MethodPut, "/activities/A-109/enrollment", c01, map[string]any{"active": false})
	if r["already"] != true || num(r["count"]) != 0 {
		t.Errorf("重复退出应幂等且不再减名额: %v", r)
	}
	// 退出后名额可由他人占用
	e.ok(http.MethodPut, "/activities/A-109/enrollment", s02, map[string]any{"active": true})
	// 重新报名复用同一报名行，产生新的记录
	r = e.ok(http.MethodPut, "/activities/A-108/enrollment", c01, map[string]any{"active": true})
	if r["already"] != true {
		t.Fatalf("c01 应已报名 A-108: %v", r)
	}
	recBefore := str(r["record_id"])
	originalEnrollID := str(r["id"])
	if recBefore == "" {
		t.Fatalf("首次报名应返回记录号: %v", r)
	}
	e.ok(http.MethodPut, "/activities/A-108/enrollment", c01, map[string]any{"active": false})
	r = e.ok(http.MethodPut, "/activities/A-108/enrollment", c01, map[string]any{"active": true})
	if str(r["id"]) != originalEnrollID || r["already"] != false || r["joined"] != true || str(r["record_id"]) == "" || str(r["record_id"]) == recBefore {
		t.Errorf("重新报名应复用同一报名行并生成新记录: %v（原报名 %s，原记录 %s）", r, originalEnrollID, recBefore)
	}
	if len(recordsOf(e.state(c01), "A-108")) != 1 {
		t.Errorf("重新报名后应恰好一条记录")
	}
	_ = enrollID

	// 满员：A-107 名额 1 已被 s01 占用
	full := e.fail(http.MethodPut, "/activities/A-107/enrollment", s02, map[string]any{"active": true}, 409, "FULL")
	if num(full["capacity"]) != 1 || num(full["count"]) != 1 {
		t.Errorf("满员错误应带容量信息: %v", full)
	}
	// 已结束/已撤销活动不能报名
	e.fail(http.MethodPut, "/activities/A-C01/enrollment", s02, map[string]any{"active": true}, 409, "INVALID_STATE")
	e.fail(http.MethodPut, "/activities/A-CAN1/enrollment", s02, map[string]any{"active": true}, 409, "INVALID_STATE")
	// 其他学院学生看不到活动 → 404
	d01 := e.login("d01")
	e.fail(http.MethodPut, "/activities/A-101/enrollment", d01, map[string]any{"active": true}, 404, "NOT_FOUND")
	// 角色限制
	e.fail(http.MethodPut, "/activities/A-101/enrollment", host, map[string]any{"active": true}, 403, "FORBIDDEN")
	e.fail(http.MethodPut, "/activities/A-101/enrollment", s01, map[string]any{}, 422, "VALIDATION_ERROR")

	// 到报名截止自动停止报名与退出：把 A-102 的截止与开始改到过去（仍为 published）
	e.ok(http.MethodPut, "/activities/A-102/enrollment", c01, map[string]any{"active": true})
	past := e.now().Add(-5 * time.Minute)
	e.exec(`UPDATE activities SET start_at=$2, deadline=$2, end_at=$3 WHERE id=$1`, "A-102", past, e.now().Add(30*time.Minute))
	e.fail(http.MethodPut, "/activities/A-102/enrollment", s02, map[string]any{"active": true}, 409, "DEADLINE_PASSED")
	e.fail(http.MethodPut, "/activities/A-102/enrollment", c01, map[string]any{"active": false}, 409, "DEADLINE_PASSED")
	// 已报者仍在名单中，等待带队人处理（未开展待处理提示）
	st := e.state(stu1)
	if a := findActivity(t, st, "A-102"); a["pending_close"] != true || num(a["count"]) != 1 {
		t.Errorf("逾期未开场场次应提示待关闭: %v", a)
	}
}

func TestConcurrentLastSeat(t *testing.T) {
	e := newTestEnv(t)
	host, audit := e.login("host"), e.login("audit")
	id, _ := e.createActivity(host, e.activityBody("最后一张席位并发测试", 1))

	// 38 个本院学生账号（stu1、stu2、s01–s06、c01–c30）同时抢 1 个名额
	accounts := []string{"stu1", "stu2", "s01", "s02", "s03", "s04", "s05", "s06"}
	for i := 1; i <= 30; i++ {
		accounts = append(accounts, fmt.Sprintf("c%02d", i))
	}
	tokens := make([]string, len(accounts))
	for i, a := range accounts {
		tokens[i] = e.login(a)
	}
	type res struct {
		status int
		body   map[string]any
	}
	results := make([]res, len(tokens))
	startCh := make(chan struct{})
	doneCh := make(chan struct{}, len(tokens))
	for i := range tokens {
		go func(i int) {
			<-startCh
			r := e.req(http.MethodPut, "/activities/"+id+"/enrollment", tokens[i], map[string]any{"active": true})
			results[i] = res{r.Status, r.Body}
			doneCh <- struct{}{}
		}(i)
	}
	close(startCh)
	for range tokens {
		<-doneCh
	}
	okCount, fullCount := 0, 0
	for _, r := range results {
		switch r.status {
		case 200:
			okCount++
		case 409:
			if str(r.body["code"]) != "FULL" {
				t.Errorf("并发失败应为 FULL，实际 %v", r.body)
			}
			fullCount++
		default:
			t.Errorf("并发报名出现非预期状态: %d %v", r.status, r.body)
		}
	}
	if okCount != 1 || fullCount != len(tokens)-1 {
		t.Fatalf("最后 1 席并发结果应为 1 成功 %d 满员，实际 %d/%d", len(tokens)-1, okCount, fullCount)
	}
	// 审核人视角：活动计数、记录数、报名行一致
	st := e.state(audit)
	a := findActivity(t, st, id)
	if num(a["count"]) != 1 || len(recordsOf(st, id)) != 1 {
		t.Errorf("并发后计数/记录不一致: count=%v records=%d", a["count"], len(recordsOf(st, id)))
	}
	var n int
	if err := e.app.DB.QueryRow(context.Background(), `SELECT count(*) FROM enrollments WHERE activity_id=$1 AND state='active'`, id).Scan(&n); err != nil || n != 1 {
		t.Errorf("数据库有效报名行应为 1，实际 %d err=%v", n, err)
	}
}

func TestConcurrentOverlappingEnrollment(t *testing.T) {
	e := newTestEnv(t)
	host, stu1 := e.login("host"), e.login("stu1")
	day := e.dayAt(4, 9, 0)
	mk := func(title string, sh, eh int) string {
		b := e.activityBody(title, 10)
		b["start_at"] = e.iso(time.Date(day.Year(), day.Month(), day.Day(), sh, 0, 0, 0, e.loc))
		b["deadline"] = b["start_at"]
		b["end_at"] = e.iso(time.Date(day.Year(), day.Month(), day.Day(), eh, 0, 0, 0, e.loc))
		id, _ := e.createActivity(host, b)
		return id
	}
	// stu1 已报 14:00–16:00（A-101 是 d+2 不同日；这里用 d+4 自建）
	a := mk("相交测试甲", 10, 12)
	b := mk("相交测试乙", 11, 13)
	c := mk("相邻测试丙", 12, 13)
	type res struct {
		status int
		body   map[string]any
	}
	ch := make(chan res, 2)
	go func() {
		r := e.req(http.MethodPut, "/activities/"+a+"/enrollment", stu1, map[string]any{"active": true})
		ch <- res{r.Status, r.Body}
	}()
	go func() {
		r := e.req(http.MethodPut, "/activities/"+b+"/enrollment", stu1, map[string]any{"active": true})
		ch <- res{r.Status, r.Body}
	}()
	okN, conflictN := 0, 0
	for i := 0; i < 2; i++ {
		r := <-ch
		if r.status == 200 {
			okN++
		} else if r.status == 409 && str(r.body["code"]) == "TIME_CONFLICT" {
			conflictN++
		} else {
			t.Errorf("并发相交报名出现非预期响应: %d %v", r.status, r.body)
		}
	}
	if okN != 1 || conflictN != 1 {
		t.Fatalf("并发相交报名应只通过一场，实际 ok=%d conflict=%d", okN, conflictN)
	}
	// 相邻场次（12:00 开始）允许，因为成功的必为 10–12 或 11–13；
	// 若成功的是 11–13，则 12–13 交叠；若成功的是 10–12，则首尾相接允许。
	st := e.state(stu1)
	aJoined := findActivity(t, st, a)["joined"] == true
	r := e.req(http.MethodPut, "/activities/"+c+"/enrollment", stu1, map[string]any{"active": true})
	if aJoined && r.Status != 200 {
		t.Errorf("10–12 与 12–13 首尾相接应允许: %d %v", r.Status, r.Body)
	}
	if !aJoined && (r.Status != 409 || str(r.Body["code"]) != "TIME_CONFLICT") {
		t.Errorf("11–13 与 12–13 交叠应拒绝: %d %v", r.Status, r.Body)
	}
}

func TestAttendanceLiveAndLockout(t *testing.T) {
	e := newTestEnv(t)
	host, audit, stu1, s01, s02, s04 := e.login("host"), e.login("audit"), e.login("stu1"), e.login("s01"), e.login("s02"), e.login("s04")

	// 1) 活动创建/发布/报名
	b := e.activityBody("现场考勤与任务确认测试", 5)
	id, v := e.createActivity(host, b)
	for _, tok := range []string{stu1, s02, s04} {
		e.ok(http.MethodPut, "/activities/"+id+"/enrollment", tok, map[string]any{"active": true})
	}
	// 2) 未开场不能签到/生成动态码
	e.fail(http.MethodPost, "/activities/"+id+"/attendance", stu1, map[string]any{"kind": "in", "code": "123456", "method": "manual"}, 409, "PHASE_CHANGED")
	e.fail(http.MethodPost, "/activities/"+id+"/rounds", host, map[string]any{}, 409, "PHASE_CHANGED")
	// 3) 时间前移：活动将于 2 分钟前开始（测试内调整数据库时间，模拟时间流逝）
	now := e.now().Truncate(time.Second)
	start := now.Add(-10 * time.Minute)
	dayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, e.loc)
	if start.Before(dayStart) {
		start = dayStart
	}
	end := now.Add(20 * time.Minute)
	e.exec(`UPDATE activities SET start_at=$2, deadline=$2, end_at=$3 WHERE id=$1`, id, start, end)
	// 开场
	r := e.ok(http.MethodPost, "/activities/"+id+"/actions", host, map[string]any{"action": "open", "version": v})
	v = num(r["version"])
	if str(r["status"]) != "in" {
		t.Fatalf("开场后状态应为 in: %v", r["status"])
	}
	// 4) 动态码：同轮保持不变；学生无权生成
	r = e.ok(http.MethodPost, "/activities/"+id+"/rounds", host, map[string]any{})
	codeIn := str(r["code"])
	if len(codeIn) != 6 || str(r["kind"]) != "in" || str(r["expires_at"]) == "" {
		t.Fatalf("轮次响应不符合契约: %v", r)
	}
	r2 := e.ok(http.MethodPost, "/activities/"+id+"/rounds", host, map[string]any{})
	if str(r2["code"]) != codeIn || str(r2["round_id"]) != str(r["round_id"]) || r2["reused"] != true {
		t.Errorf("同轮应保持同一短码与失效时间: %v vs %v", r2, r)
	}
	e.fail(http.MethodPost, "/activities/"+id+"/rounds", stu1, map[string]any{}, 403, "FORBIDDEN")
	// 5) 连续 5 次错码 → 暂停 60 秒（s04）
	wrong := "000000"
	if codeIn == wrong {
		wrong = "111111"
	}
	for i := 1; i <= 4; i++ {
		er := e.fail(http.MethodPost, "/activities/"+id+"/attendance", s04, map[string]any{"kind": "in", "code": wrong, "method": "manual"}, 422, "CODE_INVALID")
		if num(er["remaining"]) != 5-i {
			t.Errorf("第 %d 次错码剩余次数应为 %d: %v", i, 5-i, er)
		}
	}
	lock := e.fail(http.MethodPost, "/activities/"+id+"/attendance", s04, map[string]any{"kind": "in", "code": wrong, "method": "manual"}, 429, "TOO_MANY_REQUESTS")
	if ra := num(lock["retry_after"]); ra < 1 || ra > 60 {
		t.Errorf("暂停秒数应在 1–60: %v", lock)
	}
	e.fail(http.MethodPost, "/activities/"+id+"/attendance", s04, map[string]any{"kind": "in", "code": codeIn, "method": "manual"}, 429, "TOO_MANY_REQUESTS")
	// 其他学生不受影响；拒绝时无成功事件
	var evCount int
	e.app.DB.QueryRow(context.Background(), `SELECT count(*) FROM attendance_events WHERE activity_id=$1 AND student_id='U-S04'`, id).Scan(&evCount)
	if evCount != 0 {
		t.Errorf("被锁定的学生不应写入任何考勤事件，实际 %d", evCount)
	}
	// 6) 正常签到（手动短码），重复同阶段返回原回执；未报名拒绝
	rIn := e.ok(http.MethodPost, "/activities/"+id+"/attendance", stu1, map[string]any{"kind": "in", "code": codeIn, "method": "manual"})
	evIn := str(rIn["event_id"])
	if rIn["already"] != false || evIn == "" || str(rIn["server_at"]) == "" {
		t.Errorf("首次签到回执不正确: %v", rIn)
	}
	if _, leaked := rIn["code"]; leaked {
		t.Error("考勤响应不应回显动态码")
	}
	rAgain := e.ok(http.MethodPost, "/activities/"+id+"/attendance", stu1, map[string]any{"kind": "in", "code": codeIn, "method": "manual"})
	if rAgain["already"] != true || str(rAgain["event_id"]) != evIn {
		t.Errorf("重复签到应返回原回执: %v", rAgain)
	}
	e.fail(http.MethodPost, "/activities/"+id+"/attendance", s01, map[string]any{"kind": "in", "code": codeIn, "method": "manual"}, 403, "NOT_ENROLLED")
	// 未切换签退前不能签退
	e.fail(http.MethodPost, "/activities/"+id+"/attendance", stu1, map[string]any{"kind": "out", "code": codeIn, "method": "manual"}, 409, "PHASE_CHANGED")
	// 7) 切到签退：旧签到码作废，新签退码生效
	r = e.ok(http.MethodPost, "/activities/"+id+"/actions", host, map[string]any{"action": "switch_out", "version": v})
	v = num(r["version"])
	if str(r["status"]) != "out" {
		t.Fatalf("切换后状态应为 out: %v", r["status"])
	}
	e.fail(http.MethodPost, "/activities/"+id+"/attendance", s02, map[string]any{"kind": "in", "code": codeIn, "method": "manual"}, 409, "PHASE_CHANGED")
	r = e.ok(http.MethodPost, "/activities/"+id+"/rounds", host, map[string]any{})
	codeOut := str(r["code"])
	if str(r["kind"]) != "out" {
		t.Errorf("切换后轮次应为 out: %v", r)
	}
	// 签到码失效（按 in 提交即使码对也不行）
	e.fail(http.MethodPost, "/activities/"+id+"/attendance", s02, map[string]any{"kind": "in", "code": codeIn, "method": "manual"}, 409, "PHASE_CHANGED")
	// 未签到先签退 → OUT_WITHOUT_IN
	e.fail(http.MethodPost, "/activities/"+id+"/attendance", s02, map[string]any{"kind": "out", "code": codeOut, "method": "manual"}, 409, "OUT_WITHOUT_IN")
	// stu1 扫码签退
	rOut := e.ok(http.MethodPost, "/activities/"+id+"/attendance", stu1, map[string]any{"kind": "out", "code": codeOut, "method": "manual"})
	if rOut["already"] != false || str(rOut["kind"]) != "out" {
		t.Errorf("签退回执不正确: %v", rOut)
	}
	// 8) 任务完成确认：角色/字段校验
	e.fail(http.MethodPost, "/activities/"+id+"/completion", audit, map[string]any{"ids": []string{"x"}, "done": true}, 403, "FORBIDDEN")
	st := e.state(host)
	rStu1 := str(recordOfStudent(t, st, id, "U-STU1")["id"])
	rS02 := str(recordOfStudent(t, st, id, "U-S02")["id"])
	rS04 := str(recordOfStudent(t, st, id, "U-S04")["id"])
	e.fail(http.MethodPost, "/activities/"+id+"/completion", host, map[string]any{"ids": []string{rStu1}, "done": false, "note": ""}, 422, "VALIDATION_ERROR")
	e.fail(http.MethodPost, "/activities/"+id+"/completion", host, map[string]any{"ids": []string{}, "done": true}, 422, "VALIDATION_ERROR")
	e.fail(http.MethodPost, "/activities/"+id+"/completion", host, map[string]any{"ids": []string{rStu1, "R-NOT-EXIST"}, "done": true}, 422, "VALIDATION_ERROR")
	// 尚未结束：记录仍为 active；批量确认 stu1 完成
	e.ok(http.MethodPost, "/activities/"+id+"/completion", host, map[string]any{"ids": []string{rStu1}, "done": true, "note": "完成分区清扫"})
	// 时间前移：将签到/签退时刻改为 7 分钟前 / 3 分钟前，形成 4 分钟有效区间
	e.exec(`UPDATE attendance_events SET server_at=$2 WHERE activity_id=$1 AND kind='in'`, id, now.Add(-7*time.Minute))
	e.exec(`UPDATE attendance_events SET server_at=$2 WHERE activity_id=$1 AND kind='out'`, id, now.Add(-3*time.Minute))
	// 9) 提前结束（须理由）
	e.fail(http.MethodPost, "/activities/"+id+"/actions", host, map[string]any{"action": "close", "reason": "", "version": v}, 422, "VALIDATION_ERROR")
	r = e.ok(http.MethodPost, "/activities/"+id+"/actions", host, map[string]any{"action": "close", "reason": "任务提前完成", "version": v})
	v = num(r["version"])
	if str(r["status"]) != "closed" {
		t.Fatalf("结束后状态应为 closed: %v", r["status"])
	}
	// 结束后停码：动态码不可再生成，考勤不可再写
	e.fail(http.MethodPost, "/activities/"+id+"/rounds", host, map[string]any{}, 409, "PHASE_CHANGED")
	e.fail(http.MethodPost, "/activities/"+id+"/attendance", stu1, map[string]any{"kind": "out", "code": codeOut, "method": "manual"}, 409, "PHASE_CHANGED")
	// 10) 结场判定
	hs := e.state(host)
	rec1 := findRecord(t, hs, rStu1)
	if str(rec1["status"]) != "ready" || num(rec1["suggested"]) != 4 || str(rec1["anomaly"]) != "" {
		t.Errorf("正常记录应为 ready 且建议 4 分钟: %v", rec1)
	}
	recS02 := findRecord(t, hs, rS02)
	if str(recS02["status"]) != "exception" || str(recS02["anomaly"]) != "缺签到和签退" || num(recS02["suggested"]) != 0 {
		t.Errorf("无考勤记录应为异常待核实: %v", recS02)
	}
	recS04 := findRecord(t, hs, rS04)
	if str(recS04["status"]) != "exception" || num(recS04["suggested"]) != 0 {
		t.Errorf("无考勤记录应为异常: %v", recS04)
	}
	// 审核：正常记录通过（4 分钟）；异常记录不能直接通过
	r = e.ok(http.MethodPost, "/decisions", audit, map[string]any{"items": []map[string]any{{"id": rStu1, "version": num(rec1["version"])}}, "action": "approve", "reason": "现场核实完成"})
	if num(r["after"]) != 226 { // stu1 原 222 + 4
		t.Errorf("stu1 认定后应为 226 分钟，实际 %v", r["after"])
	}
	if nu := findStudent(t, e.state(stu1), "U-STU1"); num(nu["minutes"]) != 226 || num(nu["version"]) == 0 {
		t.Errorf("stu1 有效分钟应为 226: %v", nu)
	}
	e.fail(http.MethodPost, "/decisions", audit, map[string]any{"items": []map[string]any{{"id": rS02, "version": num(recS02["version"])}}, "action": "approve", "reason": ""}, 409, "INVALID_STATE")
	// 已认定记录不能再改任务完成情况
	e.fail(http.MethodPost, "/activities/"+id+"/completion", host, map[string]any{"ids": []string{rStu1}, "done": false, "note": "改判"}, 409, "INVALID_STATE")
	// 不予认定必须有理由；s02 结案为不计，学生仍可查看原因并后续补充
	e.fail(http.MethodPost, "/decisions", audit, map[string]any{"items": []map[string]any{{"id": rS02, "version": num(recS02["version"])}}, "action": "reject", "reason": ""}, 422, "VALIDATION_ERROR")
	r = e.ok(http.MethodPost, "/decisions", audit, map[string]any{"items": []map[string]any{{"id": rS02, "version": num(recS02["version"])}}, "action": "reject", "reason": "无任何考勤与核实依据，不予认定"})
	recS02b := findRecord(t, e.state(s02), rS02)
	if str(recS02b["status"]) != "rejected" || num(recS02b["minutes"]) != 0 || str(recS02b["reason"]) != "无任何考勤与核实依据，不予认定" {
		t.Errorf("不予认定后记录不符合预期: %v", recS02b)
	}
	// 11) 已驳回记录可再次申请（后续补充入口）：提交 → 带队核实 → 审核通过
	// 核实区间取 now-5m 至 now-2m（活动 now-10m 开始、now 提前结束），有效 3 分钟。
	vStart, vEnd := now.Add(-5*time.Minute), now.Add(-2*time.Minute)
	r = e.ok(http.MethodPost, "/records/"+rS02+"/case", s02, map[string]any{
		"action": "submit", "start_at": e.iso(vStart), "end_at": e.iso(vEnd),
		"note": "我已到场并完成清扫，但当时未签到，请核对", "version": num(recS02b["version"]),
	})
	if str(r["case_state"]) != "SUBMITTED" || str(r["case_id"]) == "" {
		t.Fatalf("重新提交核对申请失败: %v", r)
	}
	// 同一记录只能有一个在途申请：重复提交被拒绝
	e.fail(http.MethodPost, "/records/"+rS02+"/case", s02, map[string]any{
		"action": "submit", "start_at": e.iso(vStart), "end_at": e.iso(vEnd),
		"note": "重复提交在途申请测试", "version": num(r["version"]),
	}, 409, "CASE_PENDING")
	hs = e.state(host)
	recS02c := findRecord(t, hs, rS02)
	if str(recS02c["status"]) != "submitted" || str(recS02c["case_note"]) != "我已到场并完成清扫，但当时未签到，请核对" || str(recS02c["proposed_start"]) != e.iso(vStart) {
		t.Fatalf("提交后记录字段不正确: %v", recS02c)
	}
	// 带文本不能直接通过待核实的记录
	e.fail(http.MethodPost, "/decisions", audit, map[string]any{"items": []map[string]any{{"id": rS02, "version": num(recS02c["version"])}}, "action": "approve"}, 409, "INVALID_STATE")
	r = e.ok(http.MethodPost, "/records/"+rS02+"/case", host, map[string]any{
		"action": "verify", "start_at": e.iso(vStart), "end_at": e.iso(vEnd),
		"note": "现场分组表显示其参与并完成任务，由带队人确认", "version": num(recS02c["version"]),
	})
	if str(r["case_state"]) != "VERIFIED" {
		t.Fatalf("核实后应为 VERIFIED: %v", r)
	}
	as := e.state(audit)
	recS02d := findRecord(t, as, rS02)
	if str(recS02d["status"]) != "verified" || num(recS02d["suggested"]) != 0 || str(recS02d["time_source"]) != "" || str(recS02d["verified_start"]) != e.iso(vStart) {
		t.Errorf("核实后 record 应为 verified 且未确认完成时建议为 0: %v", recS02d)
	}
	// 任务未确认完成不能通过；带队人核实后仍可补确认完成情况（记录保持待学院审核）
	e.fail(http.MethodPost, "/decisions", audit, map[string]any{"items": []map[string]any{{"id": rS02, "version": num(recS02d["version"])}}, "action": "approve", "reason": ""}, 409, "EXCEPTION_NOT_READY")
	r = e.ok(http.MethodPost, "/activities/"+id+"/completion", host, map[string]any{"ids": []string{rS02}, "done": true, "note": "经核实确认完成清扫"})
	as = e.state(audit)
	recS02d = findRecord(t, as, rS02)
	if str(recS02d["status"]) != "verified" || str(recS02d["completion"]) != "done" || num(recS02d["suggested"]) != 3 {
		t.Errorf("补确认完成后应为 verified/done/建议 3: %v", recS02d)
	}
	pv := e.ok(http.MethodPost, "/decisions/preview", audit, map[string]any{"items": []map[string]any{{"id": rS02, "version": num(recS02d["version"])}}, "action": "approve", "reason": ""})
	if num(pv["before"]) != 0 || num(pv["after"]) != 3 {
		t.Errorf("预览应为 0→3: %v", pv)
	}
	// 预览不写库：记录版本不变
	if after := findRecord(t, e.state(audit), rS02); num(after["version"]) != num(recS02d["version"]) || str(after["status"]) != "verified" {
		t.Errorf("预览不应修改记录: %v", after)
	}
	r = e.ok(http.MethodPost, "/decisions", audit, map[string]any{"items": []map[string]any{{"id": rS02, "version": num(recS02d["version"])}}, "action": "approve", "reason": "核实依据充分"})
	if num(r["after"]) != 3 {
		t.Errorf("通过后 s02 应为 3 分钟: %v", r["after"])
	}
	recS02e := findRecord(t, e.state(s02), rS02)
	if str(recS02e["status"]) != "approved" || num(recS02e["minutes"]) != 3 || str(recS02e["time_source"]) != "verified" {
		t.Errorf("核实通过记录应为 approved/3/verified: %v", recS02e)
	}
}

func TestAutoCloseAndUnstartedClose(t *testing.T) {
	e := newTestEnv(t)
	host, audit, s02, s04, stu1, c01 := e.login("host"), e.login("audit"), e.login("s02"), e.login("s04"), e.login("stu1"), e.login("c01")

	// ---- 超窗自动结场（opens → 超过 end+15m 后任何访问触发幂等结场）----
	id, v := e.createActivity(host, e.activityBody("超窗自动结场测试", 10))
	e.ok(http.MethodPut, "/activities/"+id+"/enrollment", s02, map[string]any{"active": true})
	now := e.now().Truncate(time.Second)
	e.exec(`UPDATE activities SET start_at=$2, deadline=$2, end_at=$3 WHERE id=$1`, id, now.Add(-30*time.Minute), now.Add(20*time.Minute))
	r := e.ok(http.MethodPost, "/activities/"+id+"/actions", host, map[string]any{"action": "open", "version": v})
	v = num(r["version"])
	r = e.ok(http.MethodPost, "/activities/"+id+"/rounds", host, map[string]any{})
	code := str(r["code"])
	// 模拟时间流逝：计划结束变为 20 分钟前（超过 15 分钟签退窗口）
	e.exec(`UPDATE activities SET start_at=$2, deadline=$2, end_at=$3 WHERE id=$1`, id, now.Add(-80*time.Minute), now.Add(-20*time.Minute))
	// 读取 state 触发自动结场
	st := e.state(host)
	act := findActivity(t, st, id)
	if str(act["status"]) != "closed" || act["closed_at"] == nil {
		t.Fatalf("超过签退窗口后应自动结场: %v", act)
	}
	rec := recordOfStudent(t, st, id, "U-S02")
	if str(rec["status"]) != "exception" || str(rec["anomaly"]) != "缺签到和签退" {
		t.Errorf("未签到者自动结场后应为无考勤待核实: %v", rec)
	}
	// 结场后停码：码失效、考勤拒绝
	e.fail(http.MethodPost, "/activities/"+id+"/attendance", s02, map[string]any{"kind": "in", "code": code, "method": "manual"}, 409, "PHASE_CHANGED")
	e.fail(http.MethodPost, "/activities/"+id+"/rounds", host, map[string]any{}, 409, "PHASE_CHANGED")
	// 再次读取不重复结场（版本不再增长）
	vClosed := num(findActivity(t, e.state(host), id)["version"])
	e.state(host)
	if v2 := num(findActivity(t, e.state(host), id)["version"]); v2 != vClosed {
		t.Errorf("自动结场应幂等，版本不应再次变化: %d vs %d", vClosed, v2)
	}

	// ---- 手动结束与自动结场并发：只结场一次 ----
	id2, v2 := e.createActivity(host, e.activityBody("并发结场测试", 10))
	e.ok(http.MethodPut, "/activities/"+id2+"/enrollment", s04, map[string]any{"active": true})
	e.exec(`UPDATE activities SET start_at=$2, deadline=$2, end_at=$3 WHERE id=$1`, id2, now.Add(-30*time.Minute), now.Add(20*time.Minute))
	r = e.ok(http.MethodPost, "/activities/"+id2+"/actions", host, map[string]any{"action": "open", "version": v2})
	v2 = num(r["version"])
	// 计划结束改到 20 分钟前，同时并发：两次手动 close + 一次 state 读取
	closeVersion := v2
	results := make(chan hresp, 3)
	go func() {
		results <- e.req(http.MethodPost, "/activities/"+id2+"/actions", host, map[string]any{"action": "close", "reason": "正常结束", "version": closeVersion})
	}()
	go func() {
		results <- e.req(http.MethodPost, "/activities/"+id2+"/actions", host, map[string]any{"action": "close", "reason": "正常结束", "version": closeVersion})
	}()
	go func() {
		results <- e.req(http.MethodGet, "/state", audit, nil)
	}()
	okClose := 0
	for i := 0; i < 3; i++ {
		r := <-results
		switch r.Status {
		case 200:
			if r.Body["status"] != nil && str(r.Body["status"]) == "closed" {
				okClose++
			}
		case 409:
			// STALE_VERSION / PHASE_CHANGED / INVALID_STATE 均可接受
		default:
			t.Errorf("并发结场出现非预期响应: %d %s", r.Status, string(r.Raw))
		}
	}
	if okClose != 1 {
		t.Errorf("并发结场应恰好 1 次成功关闭，实际 %d", okClose)
	}
	if recs := recordsOf(e.state(audit), id2); len(recs) != 1 {
		t.Errorf("结场后记录应恰好 1 条，实际 %d", len(recs))
	}

	// ---- 未开场且已过开始时间：只能填原因关闭，不判学生缺勤 ----
	id3, v3 := e.createActivity(host, e.activityBody("未开展待处理测试", 10))
	e.ok(http.MethodPut, "/activities/"+id3+"/enrollment", c01, map[string]any{"active": true})
	e.exec(`UPDATE activities SET start_at=$2, deadline=$2, end_at=$3 WHERE id=$1`, id3, now.Add(-30*time.Minute), now.Add(-10*time.Minute))
	st = e.state(host)
	if a := findActivity(t, st, id3); a["pending_close"] != true {
		t.Errorf("未开场逾期场次应提示 pending_close: %v", a)
	}
	// 已过计划结束时间，不能开场
	e.fail(http.MethodPost, "/activities/"+id3+"/actions", host, map[string]any{"action": "open", "version": v3}, 409, "PHASE_CHANGED")
	// 不能撤销（已到开始时间），只能关闭且必须填原因
	e.fail(http.MethodPost, "/activities/"+id3+"/actions", host, map[string]any{"action": "cancel", "reason": "临时取消", "version": v3}, 409, "PHASE_CHANGED")
	e.fail(http.MethodPost, "/activities/"+id3+"/actions", host, map[string]any{"action": "close", "reason": "", "version": v3}, 422, "VALIDATION_ERROR")
	r = e.ok(http.MethodPost, "/activities/"+id3+"/actions", host, map[string]any{"action": "close", "reason": "带队人临时出差，场次未开展", "version": v3})
	if str(r["status"]) != "closed" {
		t.Fatalf("未开展场次关闭后应为 closed: %v", r["status"])
	}
	if recs := recordsOf(e.state(audit), id3); len(recs) != 0 {
		t.Errorf("未开展场次不应给学生生成缺勤记录，实际 %d 条", len(recs))
	}
	c01state := e.state(c01)
	if a := findActivity(t, c01state, id3); num(a["count"]) != 0 || a["joined"] != false || str(a["enrollment_state"]) != "cancelled" || str(a["reason"]) != "带队人临时出差，场次未开展" {
		t.Errorf("未开展关闭后学生端展示不正确: %v", a)
	}
	// 未开展关闭后可重新报名同日其他不冲突活动
	body := e.activityBody("同日其他活动", 10)
	body["start_at"] = e.iso(e.dayAt(1, 15, 0))
	body["deadline"] = body["start_at"]
	body["end_at"] = e.iso(e.dayAt(1, 17, 0))
	id4, _ := e.createActivity(host, body)
	e.ok(http.MethodPut, "/activities/"+id4+"/enrollment", c01, map[string]any{"active": true})
	_ = stu1
}
