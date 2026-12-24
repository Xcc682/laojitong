package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
)

// 高德地图选点（Web 端活动定位围栏辅助）：
//   - JS API Key 只用于浏览器加载高德 JS SDK 渲染地图（前端可见，属公开标识）；
//   - Web 服务 Key 仅保存在服务端，用于地点搜索与逆地理编码代理，绝不下发前端；
//   - 地图展示坐标系为 GCJ-02，写入数据库与围栏判定仍为 WGS84，前端负责换算。
//
// 两个环境变量任一缺失时接口优雅降级（enabled=false），前端继续支持校区预设与手动坐标。
const (
	amapSearchLimit    = 8
	amapMaxBodyBytes   = 2 << 20
	amapRequestTimeout = 8 * time.Second
)

// amapRESTBase / amapWebBase 可被测试替换为本地 httptest 地址。
var (
	amapRESTBase = "https://restapi.amap.com"
	amapWebBase  = "https://webapi.amap.com"
)

var amapHTTPClient = &http.Client{Timeout: amapRequestTimeout}

// amapText 兼容高德部分接口把缺省字符串返回为 [] 或 null 的情况。
type amapText string

func (t *amapText) UnmarshalJSON(b []byte) error {
	*t = ""
	b = bytes.TrimSpace(b)
	if len(b) == 0 || string(b) == "null" {
		return nil
	}
	var s string
	if err := json.Unmarshal(b, &s); err == nil {
		*t = amapText(s)
		return nil
	}
	var arr []string
	if err := json.Unmarshal(b, &arr); err == nil {
		*t = amapText(strings.Join(arr, ""))
	}
	return nil
}

func (a *App) mapsConfigured() bool {
	return a != nil && a.Cfg != nil &&
		strings.TrimSpace(a.Cfg.AMapJSKey) != "" &&
		strings.TrimSpace(a.Cfg.AMapWebKey) != "" &&
		strings.TrimSpace(a.Cfg.AMapSecurityCode) != ""
}

// handleMapConfig 返回地图初始化参数（不含 Web 服务 Key 与安全密钥）。
// 安全密钥仅由服务端在 /_AMapService 代理中注入；浏览器只拿到同源代理前缀 service_host。
func (a *App) handleMapConfig(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	enabled := a.mapsConfigured()
	msg := ""
	if !enabled {
		msg = "地图服务尚未配置（缺少 LJT_AMAP_JS_KEY / LJT_AMAP_WEB_KEY / LJT_AMAP_SECURITY_CODE），可继续使用校区演示坐标或手动填写经纬度"
	}
	body := map[string]any{
		"enabled":           enabled,
		"key":               "",
		"coordinate_system": "gcj02",
		"storage_system":    "wgs84",
		"provider":          "amap",
		"message":           msg,
	}
	if enabled {
		body["key"] = strings.TrimSpace(a.Cfg.AMapJSKey)
		body["service_host"] = "/api/v1/_AMapService"
	}
	writeJSON(c, http.StatusOK, body)
}

// handleAMapProxy 按高德官方推荐的安全密钥代理方式转发 JS API 2.0 的 REST 请求：
// 浏览器设置 serviceHost=/api/v1/_AMapService，服务端在此追加 jscode 后转发，
// 安全密钥永不下发前端。只允许 GET，且仅放行 /v3/ 与 /v4/ 下的路径，避免成为开放代理。
func (a *App) handleAMapProxy(c *gin.Context) {
	rid := requestIDOf(c)
	if c.Request.Method != http.MethodGet {
		writeError(c, rid, &APIError{Status: http.StatusMethodNotAllowed, Code: "METHOD_NOT_ALLOWED", Message: "仅支持 GET 请求"})
		return
	}
	sec := ""
	if a != nil && a.Cfg != nil {
		sec = strings.TrimSpace(a.Cfg.AMapSecurityCode)
	}
	if sec == "" {
		writeError(c, rid, &APIError{Status: http.StatusServiceUnavailable, Code: "MAPS_UNAVAILABLE", Message: "地图服务尚未配置"})
		return
	}
	path := c.Param("path")
	if !strings.HasPrefix(path, "/v3/") && !strings.HasPrefix(path, "/v4/") {
		writeError(c, rid, errNotFound("地图接口不存在"))
		return
	}
	if strings.Contains(path, "..") {
		writeError(c, rid, errNotFound("地图接口不存在"))
		return
	}
	q := url.Values{}
	for k, vs := range c.Request.URL.Query() {
		if k == "jscode" {
			continue
		}
		for _, v := range vs {
			q.Add(k, v)
		}
	}
	q.Set("jscode", sec)
	base := amapRESTBase
	if strings.HasPrefix(path, "/v4/map/styles") {
		base = amapWebBase
	}
	target := base + path + "?" + q.Encode()
	ctx, cancel := context.WithTimeout(c.Request.Context(), amapRequestTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		writeError(c, rid, &APIError{Status: http.StatusBadGateway, Code: "MAPS_UPSTREAM", Message: "地图请求构造失败，请稍后重试"})
		return
	}
	req.Header.Set("Accept", "application/json")
	resp, err := amapHTTPClient.Do(req)
	if err != nil {
		log.Printf("[%s] amap service %s request error: %v", rid, safeAMapPath(path), err)
		writeError(c, rid, &APIError{Status: http.StatusBadGateway, Code: "MAPS_UPSTREAM", Message: "地图服务暂时不可用，请稍后重试"})
		return
	}
	defer resp.Body.Close()
	body, readErr := io.ReadAll(io.LimitReader(resp.Body, amapMaxBodyBytes+1))
	if readErr != nil || len(body) > amapMaxBodyBytes {
		writeError(c, rid, &APIError{Status: http.StatusBadGateway, Code: "MAPS_UPSTREAM", Message: "地图服务响应异常，请稍后重试"})
		return
	}
	if resp.StatusCode != http.StatusOK {
		log.Printf("[%s] amap service %s http %d", rid, safeAMapPath(path), resp.StatusCode)
		writeError(c, rid, &APIError{Status: http.StatusBadGateway, Code: "MAPS_UPSTREAM", Message: "地图服务暂时不可用，请稍后重试"})
		return
	}
	ct := resp.Header.Get("Content-Type")
	if ct == "" {
		ct = "application/json; charset=utf-8"
	}
	c.Header("Cache-Control", "no-store")
	c.Data(http.StatusOK, ct, body)
}

// safeAMapPath 仅保留固定前缀路径用于日志，避免把查询串里的 Key/jscode 写入日志。
func safeAMapPath(p string) string {
	if len(p) > 64 {
		return p[:64]
	}
	return p
}

type amapStatus struct {
	Status amapText `json:"status"`
	Info   amapText `json:"info"`
	InfoC  amapText `json:"infocode"`
}

// amapFailure 把高德 REST 失败归类为面向用户的 APIError（不暴露 Key 与上游原始请求）。
func amapFailure(rid, action string, info string) *APIError {
	up := strings.ToUpper(strings.TrimSpace(info))
	log.Printf("[%s] amap %s failed: %s", rid, action, up)
	switch {
	case strings.Contains(up, "QUERY_OVER_LIMIT"), strings.Contains(up, "QPS"), strings.Contains(up, "ACCESS_TOO_FREQUENT"), strings.Contains(up, "ABROAD_DAILY"):
		return &APIError{Status: http.StatusServiceUnavailable, Code: "MAPS_QUOTA", Message: "地图查询服务繁忙或今日额度已用完，请稍后重试，也可直接点击地图选点"}
	case strings.Contains(up, "INVALID_USER_KEY"), strings.Contains(up, "USERKEY_PLAT"), strings.Contains(up, "INVALID_USER_SCODE"), strings.Contains(up, "SIGNATURE"), strings.Contains(up, "INVALID_USER_IP"), strings.Contains(up, "SERVICE_NOT_AVAILABLE"):
		return &APIError{Status: http.StatusBadGateway, Code: "MAPS_AUTH_ERROR", Message: "地图服务鉴权未通过，请联系管理员检查高德 Key 配置；也可直接点击地图选点"}
	default:
		return &APIError{Status: http.StatusBadGateway, Code: "MAPS_UPSTREAM", Message: "高德地图服务暂时不可用，请稍后重试，也可直接点击地图选点"}
	}
}

// amapGet 通过服务端 Web 服务 Key 调用高德 REST 接口（仅 GET，固定上游域名）。
func (a *App) amapGet(ctx context.Context, rid, action, path string, q url.Values) ([]byte, *APIError) {
	key := ""
	if a != nil && a.Cfg != nil {
		key = strings.TrimSpace(a.Cfg.AMapWebKey)
	}
	if key == "" {
		return nil, &APIError{Status: http.StatusServiceUnavailable, Code: "MAPS_UNAVAILABLE", Message: "地图服务尚未配置，可继续使用校区演示坐标或手动填写经纬度"}
	}
	query := url.Values{}
	for k, vs := range q {
		for _, v := range vs {
			query.Add(k, v)
		}
	}
	query.Set("key", key)
	query.Set("output", "JSON")
	target := amapRESTBase + path + "?" + query.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, &APIError{Status: http.StatusBadGateway, Code: "MAPS_UPSTREAM", Message: "地图请求构造失败，请稍后重试"}
	}
	req.Header.Set("Accept", "application/json")
	resp, err := amapHTTPClient.Do(req)
	if err != nil {
		log.Printf("[%s] amap %s request error: %v", rid, action, err)
		return nil, &APIError{Status: http.StatusBadGateway, Code: "MAPS_UPSTREAM", Message: "无法连接高德地图服务，请检查网络后重试，也可直接点击地图选点"}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		log.Printf("[%s] amap %s http %d", rid, action, resp.StatusCode)
		return nil, &APIError{Status: http.StatusBadGateway, Code: "MAPS_UPSTREAM", Message: "高德地图服务暂时不可用，请稍后重试"}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, amapMaxBodyBytes+1))
	if err != nil || len(body) > amapMaxBodyBytes {
		return nil, &APIError{Status: http.StatusBadGateway, Code: "MAPS_UPSTREAM", Message: "地图服务响应异常，请稍后重试"}
	}
	return body, nil
}

type mapPlaceItem struct {
	ID       string  `json:"id"`
	Name     string  `json:"name"`
	Address  string  `json:"address"`
	District string  `json:"district"`
	City     string  `json:"city"`
	Province string  `json:"province"`
	Lng      float64 `json:"lng"`
	Lat      float64 `json:"lat"`
}

// handleMapSearch 代理高德 POI 关键字搜索；返回 GCJ-02 坐标，由前端换算为 WGS84 后存储。
func (a *App) handleMapSearch(c *gin.Context) {
	rid := requestIDOf(c)
	keywords := strings.TrimSpace(c.Query("keywords"))
	if keywords == "" || utf8.RuneCountInString(keywords) > 60 {
		writeError(c, rid, &APIError{Status: http.StatusUnprocessableEntity, Code: "VALIDATION_ERROR", Field: "keywords", Message: "请输入 1–60 个字的地点关键词"})
		return
	}
	city := strings.TrimSpace(c.Query("city"))
	if utf8.RuneCountInString(city) > 24 {
		writeError(c, rid, &APIError{Status: http.StatusUnprocessableEntity, Code: "VALIDATION_ERROR", Field: "city", Message: "城市名称过长"})
		return
	}
	if city == "" {
		city = "莆田"
	}
	q := url.Values{}
	q.Set("keywords", keywords)
	q.Set("city", city)
	q.Set("citylimit", "false")
	q.Set("offset", fmt.Sprintf("%d", amapSearchLimit))
	q.Set("page", "1")
	q.Set("extensions", "base")
	body, apiErr := a.amapGet(c.Request.Context(), rid, "place/text", "/v3/place/text", q)
	if apiErr != nil {
		writeError(c, rid, apiErr)
		return
	}
	var upstream struct {
		amapStatus
		Pois []struct {
			ID       amapText `json:"id"`
			Name     amapText `json:"name"`
			Address  amapText `json:"address"`
			Adname   amapText `json:"adname"`
			Cityname amapText `json:"cityname"`
			Pname    amapText `json:"pname"`
			Location amapText `json:"location"`
		} `json:"pois"`
	}
	if err := json.Unmarshal(body, &upstream); err != nil {
		writeError(c, rid, &APIError{Status: http.StatusBadGateway, Code: "MAPS_UPSTREAM", Message: "地图服务返回数据格式异常，请稍后重试"})
		return
	}
	if string(upstream.Status) != "1" {
		writeError(c, rid, amapFailure(rid, "place/text", string(upstream.Info)))
		return
	}
	items := make([]mapPlaceItem, 0, len(upstream.Pois))
	for _, p := range upstream.Pois {
		if len(items) >= amapSearchLimit {
			break
		}
		name := strings.TrimSpace(string(p.Name))
		if name == "" {
			continue
		}
		parts := strings.Split(strings.TrimSpace(string(p.Location)), ",")
		if len(parts) != 2 {
			continue
		}
		var lng, lat float64
		if _, err := fmt.Sscan(parts[0], &lng); err != nil {
			continue
		}
		if _, err := fmt.Sscan(parts[1], &lat); err != nil {
			continue
		}
		if !validLng(lng) || !validLat(lat) || (lng == 0 && lat == 0) {
			continue
		}
		items = append(items, mapPlaceItem{
			ID:       strings.TrimSpace(string(p.ID)),
			Name:     name,
			Address:  strings.TrimSpace(string(p.Address)),
			District: strings.TrimSpace(string(p.Adname)),
			City:     strings.TrimSpace(string(p.Cityname)),
			Province: strings.TrimSpace(string(p.Pname)),
			Lng:      math.Round(lng*1e6) / 1e6,
			Lat:      math.Round(lat*1e6) / 1e6,
		})
	}
	c.Header("Cache-Control", "private, no-store")
	writeJSON(c, http.StatusOK, map[string]any{
		"items":  items,
		"count":  len(items),
		"query":  keywords,
		"city":   city,
		"source": "amap",
	})
}

// handleMapRegeo 代理逆地理编码：输入地图 GCJ-02 坐标，返回格式化地址用于展示。
func (a *App) handleMapRegeo(c *gin.Context) {
	rid := requestIDOf(c)
	lng, errLng := parseQueryFloat(c.Query("lng"))
	lat, errLat := parseQueryFloat(c.Query("lat"))
	if errLng != nil || errLat != nil || !validLng(lng) || !validLat(lat) {
		writeError(c, rid, &APIError{Status: http.StatusUnprocessableEntity, Code: "VALIDATION_ERROR", Field: "lng", Message: "请提供有效的地图经纬度"})
		return
	}
	q := url.Values{}
	q.Set("location", fmt.Sprintf("%.6f,%.6f", lng, lat))
	q.Set("extensions", "base")
	q.Set("radius", "50")
	body, apiErr := a.amapGet(c.Request.Context(), rid, "geocode/regeo", "/v3/geocode/regeo", q)
	if apiErr != nil {
		writeError(c, rid, apiErr)
		return
	}
	var upstream struct {
		amapStatus
		Regeocode struct {
			FormattedAddress amapText `json:"formatted_address"`
		} `json:"regeocode"`
	}
	if err := json.Unmarshal(body, &upstream); err != nil {
		writeError(c, rid, &APIError{Status: http.StatusBadGateway, Code: "MAPS_UPSTREAM", Message: "地图服务返回数据格式异常，请稍后重试"})
		return
	}
	if string(upstream.Status) != "1" {
		writeError(c, rid, amapFailure(rid, "geocode/regeo", string(upstream.Info)))
		return
	}
	c.Header("Cache-Control", "private, no-store")
	writeJSON(c, http.StatusOK, map[string]any{
		"address": strings.TrimSpace(string(upstream.Regeocode.FormattedAddress)),
		"lng":     lng,
		"lat":     lat,
		"source":  "amap",
	})
}

func parseQueryFloat(raw string) (float64, error) {
	return strconv.ParseFloat(strings.TrimSpace(raw), 64)
}
