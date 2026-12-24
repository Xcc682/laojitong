package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func mapTestContext(method, target string) (*gin.Context, *httptest.ResponseRecorder) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(method, target, nil)
	c.Set(ctxReqIDKey, "REQ-MAP-TEST")
	return c, w
}

func TestMapConfigOmitsSecrets(t *testing.T) {
	app := &App{Cfg: &Config{AMapJSKey: "js-key-public", AMapWebKey: "web-key-secret", AMapSecurityCode: "js-secret"}}
	c, w := mapTestContext(http.MethodGet, "/api/v1/maps/config")
	app.handleMapConfig(c)
	if w.Code != http.StatusOK {
		t.Fatalf("config status = %d", w.Code)
	}
	body := w.Body.String()
	if strings.Contains(body, "web-key-secret") || strings.Contains(body, "js-secret") {
		t.Fatal("地图配置响应不应包含 Web 服务 Key 或安全密钥")
	}
	var d struct {
		Enabled          bool   `json:"enabled"`
		Key              string `json:"key"`
		ServiceHost      string `json:"service_host"`
		CoordinateSystem string `json:"coordinate_system"`
		StorageSystem    string `json:"storage_system"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &d); err != nil {
		t.Fatal(err)
	}
	if !d.Enabled || d.Key != "js-key-public" || d.ServiceHost != "/api/v1/_AMapService" || d.CoordinateSystem != "gcj02" || d.StorageSystem != "wgs84" {
		t.Fatalf("unexpected config: %+v", d)
	}
	// 缺少安全密钥时不能启用（否则 SDK 会报 INVALID_USER_SCODE）
	partial := &App{Cfg: &Config{AMapJSKey: "js-key-public", AMapWebKey: "web-key-secret"}}
	c3, w3 := mapTestContext(http.MethodGet, "/api/v1/maps/config")
	partial.handleMapConfig(c3)
	if strings.Contains(w3.Body.String(), `"enabled":true`) {
		t.Fatal("缺少安全密钥时 mapsConfigured 应为 false")
	}

	off := &App{Cfg: &Config{}}
	c2, w2 := mapTestContext(http.MethodGet, "/api/v1/maps/config")
	off.handleMapConfig(c2)
	var d2 struct {
		Enabled bool   `json:"enabled"`
		Key     string `json:"key"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(w2.Body.Bytes(), &d2); err != nil {
		t.Fatal(err)
	}
	if d2.Enabled || d2.Key != "" || d2.Message == "" {
		t.Fatalf("未配置时应优雅降级: %+v", d2)
	}
}

func TestMapSearchProxyAndErrors(t *testing.T) {
	var gotPath string
	var gotQuery url.Values
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotQuery = r.URL.Query()
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Query().Get("keywords") {
		case "force-auth-error":
			_, _ = w.Write([]byte(`{"status":"0","info":"INVALID_USER_KEY","infocode":"10001"}`))
		case "force-quota":
			_, _ = w.Write([]byte(`{"status":"0","info":"DAILY_QUERY_OVER_LIMIT","infocode":"10003"}`))
		default:
			_, _ = w.Write([]byte(`{"status":"1","info":"OK","infocode":"10000","count":"4","pois":[
				{"id":"B1","name":"莆田学院(紫霄校区)","address":"西天尾镇紫霄东路2121号","adname":"荔城区","cityname":"莆田市","pname":"福建省","location":"119.054769,25.508916"},
				{"id":"B2","name":"空地址测试点","address":[],"adname":[],"cityname":"莆田市","pname":"福建省","location":"119.045632,25.504771"},
				{"id":"B3","name":"坏坐标","address":"x","adname":"荔城区","cityname":"莆田市","pname":"福建省","location":"bad,location"},
				{"id":"B4","name":"","address":"无名","adname":"荔城区","cityname":"莆田市","pname":"福建省","location":"119.001,25.4"}
			]}`))
		}
	}))
	defer upstream.Close()
	oldBase := amapRESTBase
	amapRESTBase = upstream.URL
	defer func() { amapRESTBase = oldBase }()

	app := &App{Cfg: &Config{AMapJSKey: "js-key", AMapWebKey: "web-secret"}}
	c, w := mapTestContext(http.MethodGet, "/api/v1/maps/search?keywords="+url.QueryEscape("莆田学院 紫霄校区")+"&city=莆田")
	app.handleMapSearch(c)
	if w.Code != http.StatusOK {
		t.Fatalf("search status=%d body=%s", w.Code, w.Body.String())
	}
	if gotPath != "/v3/place/text" {
		t.Fatalf("upstream path=%s", gotPath)
	}
	if gotQuery.Get("key") != "web-secret" || gotQuery.Get("keywords") != "莆田学院 紫霄校区" || gotQuery.Get("city") != "莆田" || gotQuery.Get("citylimit") != "false" || gotQuery.Get("output") != "JSON" || gotQuery.Get("offset") != "8" {
		t.Fatalf("upstream query=%v", gotQuery)
	}
	var d struct {
		Items []mapPlaceItem `json:"items"`
		Count int            `json:"count"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &d); err != nil {
		t.Fatal(err)
	}
	if d.Count != 2 || len(d.Items) != 2 {
		t.Fatalf("应过滤坏坐标/无名 POI 并保留 2 条: %+v", d.Items)
	}
	first := d.Items[0]
	if first.Name != "莆田学院(紫霄校区)" || first.District != "荔城区" || first.City != "莆田市" || first.Province != "福建省" || first.Lng != 119.054769 || first.Lat != 25.508916 {
		t.Fatalf("first item=%+v", first)
	}
	if d.Items[1].Address != "" || d.Items[1].District != "" {
		t.Fatalf("数组空字段应归一为空串: %+v", d.Items[1])
	}
	raw := w.Body.String()
	if strings.Contains(raw, "web-secret") || strings.Contains(raw, "js-key") {
		t.Fatal("搜索响应不应回显任何 Key")
	}

	// 空关键词 → 422
	c2, w2 := mapTestContext(http.MethodGet, "/api/v1/maps/search?keywords=")
	app.handleMapSearch(c2)
	if w2.Code != http.StatusUnprocessableEntity {
		t.Fatalf("empty keywords status=%d", w2.Code)
	}
	// 高德鉴权失败 → 502 MAPS_AUTH_ERROR（不含上游细节/Key）
	c3, w3 := mapTestContext(http.MethodGet, "/api/v1/maps/search?keywords=force-auth-error")
	app.handleMapSearch(c3)
	if w3.Code != http.StatusBadGateway || !strings.Contains(w3.Body.String(), "MAPS_AUTH_ERROR") {
		t.Fatalf("auth error status=%d body=%s", w3.Code, w3.Body.String())
	}
	// 额度用尽 → 503 MAPS_QUOTA
	c4, w4 := mapTestContext(http.MethodGet, "/api/v1/maps/search?keywords=force-quota")
	app.handleMapSearch(c4)
	if w4.Code != http.StatusServiceUnavailable || !strings.Contains(w4.Body.String(), "MAPS_QUOTA") {
		t.Fatalf("quota status=%d body=%s", w4.Code, w4.Body.String())
	}
	// 未配置 Web 服务 Key → 503 MAPS_UNAVAILABLE
	off := &App{Cfg: &Config{}}
	c5, w5 := mapTestContext(http.MethodGet, "/api/v1/maps/search?keywords=test")
	off.handleMapSearch(c5)
	if w5.Code != http.StatusServiceUnavailable || !strings.Contains(w5.Body.String(), "MAPS_UNAVAILABLE") {
		t.Fatalf("unconfigured status=%d body=%s", w5.Code, w5.Body.String())
	}
}

func TestMapRegeoProxy(t *testing.T) {
	var gotQuery url.Values
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.Query()
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Query().Get("location") == "119.100000,25.100000" {
			_, _ = w.Write([]byte(`{"status":"1","info":"OK","regeocode":{"formatted_address":[]}}`))
			return
		}
		_, _ = w.Write([]byte(`{"status":"1","info":"OK","regeocode":{"formatted_address":"福建省莆田市荔城区西天尾镇莆田学院(紫霄校区)"}}`))
	}))
	defer upstream.Close()
	oldBase := amapRESTBase
	amapRESTBase = upstream.URL
	defer func() { amapRESTBase = oldBase }()

	app := &App{Cfg: &Config{AMapWebKey: "web-secret"}}
	c, w := mapTestContext(http.MethodGet, "/api/v1/maps/regeo?lng=119.054769&lat=25.508916")
	app.handleMapRegeo(c)
	if w.Code != http.StatusOK {
		t.Fatalf("regeo status=%d body=%s", w.Code, w.Body.String())
	}
	if gotQuery.Get("location") != "119.054769,25.508916" || gotQuery.Get("key") != "web-secret" {
		t.Fatalf("upstream query=%v", gotQuery)
	}
	var d struct {
		Address string  `json:"address"`
		Lng     float64 `json:"lng"`
		Lat     float64 `json:"lat"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &d); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(d.Address, "莆田学院") || d.Lng != 119.054769 || d.Lat != 25.508916 {
		t.Fatalf("regeo=%+v", d)
	}
	// 空数组地址归一为空串
	c2, w2 := mapTestContext(http.MethodGet, "/api/v1/maps/regeo?lng=119.1&lat=25.1")
	app.handleMapRegeo(c2)
	var d2 struct {
		Address string `json:"address"`
	}
	if err := json.Unmarshal(w2.Body.Bytes(), &d2); err != nil || d2.Address != "" {
		t.Fatalf("空地址归一失败: %s %v", w2.Body.String(), err)
	}
	// 缺参数/非法坐标 → 422
	for _, target := range []string{"/api/v1/maps/regeo?lng=abc&lat=25", "/api/v1/maps/regeo?lng=200&lat=25", "/api/v1/maps/regeo?lng=NaN&lat=25"} {
		c3, w3 := mapTestContext(http.MethodGet, target)
		app.handleMapRegeo(c3)
		if w3.Code != http.StatusUnprocessableEntity {
			t.Fatalf("%s 期望 422，实际 %d: %s", target, w3.Code, w3.Body.String())
		}
	}
}

func TestAMapServiceProxyInjectsJSCode(t *testing.T) {
	var gotPath string
	var gotQuery url.Values
	rest := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotQuery = r.URL.Query()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"1","info":"OK","regeocode":{"formatted_address":"测试地址"}}`))
	}))
	defer rest.Close()
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotQuery = r.URL.Query()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"1","data":{}}`))
	}))
	defer web.Close()
	oldREST, oldWeb := amapRESTBase, amapWebBase
	amapRESTBase, amapWebBase = rest.URL, web.URL
	defer func() { amapRESTBase, amapWebBase = oldREST, oldWeb }()

	app := &App{Cfg: &Config{AMapSecurityCode: "js-secret"}}
	c, w := mapTestContext(http.MethodGet, "/api/v1/_AMapService/v3/geocode/regeo?location=119.0,25.4&key=js-key")
	c.Params = gin.Params{{Key: "path", Value: "/v3/geocode/regeo"}}
	app.handleAMapProxy(c)
	if w.Code != http.StatusOK {
		t.Fatalf("proxy status=%d body=%s", w.Code, w.Body.String())
	}
	if gotPath != "/v3/geocode/regeo" || gotQuery.Get("location") != "119.0,25.4" || gotQuery.Get("key") != "js-key" || gotQuery.Get("jscode") != "js-secret" {
		t.Fatalf("upstream path=%s query=%v", gotPath, gotQuery)
	}
	if strings.Contains(w.Body.String(), "js-secret") {
		t.Fatal("代理响应不应包含安全密钥")
	}

	// 样式请求走 webapi.amap.com，且调用方传入的旧 jscode 会被覆盖
	c2, w2 := mapTestContext(http.MethodGet, "/api/v1/_AMapService/v4/map/styles?jscode=evil")
	c2.Params = gin.Params{{Key: "path", Value: "/v4/map/styles"}}
	app.handleAMapProxy(c2)
	if w2.Code != http.StatusOK || gotPath != "/v4/map/styles" || gotQuery.Get("jscode") != "js-secret" {
		t.Fatalf("styles proxy status=%d path=%s query=%v", w2.Code, gotPath, gotQuery)
	}

	// 仅允许 GET 与 /v3/、/v4/ 路径
	for _, tc := range []struct {
		method, path string
		want         int
	}{
		{http.MethodPost, "/v3/geocode/regeo", http.StatusMethodNotAllowed},
		{http.MethodGet, "/v1/other", http.StatusNotFound},
		{http.MethodGet, "/v3/../other", http.StatusNotFound},
	} {
		cc, ww := mapTestContext(tc.method, "/api/v1/_AMapService"+tc.path)
		cc.Params = gin.Params{{Key: "path", Value: tc.path}}
		app.handleAMapProxy(cc)
		if ww.Code != tc.want {
			t.Fatalf("%s %s want %d got %d", tc.method, tc.path, tc.want, ww.Code)
		}
	}

	// 缺安全密钥 → 503
	off := &App{Cfg: &Config{}}
	c3, w3 := mapTestContext(http.MethodGet, "/api/v1/_AMapService/v3/log/init")
	c3.Params = gin.Params{{Key: "path", Value: "/v3/log/init"}}
	off.handleAMapProxy(c3)
	if w3.Code != http.StatusServiceUnavailable || !strings.Contains(w3.Body.String(), "MAPS_UNAVAILABLE") {
		t.Fatalf("unconfigured status=%d body=%s", w3.Code, w3.Body.String())
	}
}
