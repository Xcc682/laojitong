package app

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"html/template"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgtype"
)

var safeTraceCode = regexp.MustCompile(`^LJT-[0-9]{6}-[A-F0-9]{8}$`)

func (a *App) proofHMACKey() []byte {
	sec := strings.TrimSpace(os.Getenv("LJT_PROOF_SECRET"))
	if sec == "" && a != nil && a.Cfg != nil {
		sec = strings.TrimSpace(a.Cfg.DatabaseURL)
	}
	if sec == "" {
		sec = "laojitong-proof-seal-default-key-v1"
	}
	sum := sha256.Sum256([]byte("ljt-completion-proof|" + sec))
	return sum[:]
}

func generateTraceCode(now time.Time, loc *time.Location) string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return fmt.Sprintf("LJT-%s-%s", now.In(loc).Format("060102"), strings.ToUpper(hex.EncodeToString(b)))
}

func (a *App) computeProofSignature(traceCode, actID, leaderID string, serverAt time.Time, lat, lng *float64, place, photoSHA string) string {
	latS, lngS := "", ""
	if lat != nil {
		latS = fmt.Sprintf("%.6f", *lat)
	}
	if lng != nil {
		lngS = fmt.Sprintf("%.6f", *lng)
	}
	payload := strings.Join([]string{
		"v1",
		traceCode,
		actID,
		leaderID,
		fmt.Sprintf("%d", serverAt.UTC().Unix()),
		latS,
		lngS,
		strings.TrimSpace(place),
		strings.ToLower(strings.TrimSpace(photoSHA)),
	}, "|")
	mac := hmac.New(sha256.New, a.proofHMACKey())
	mac.Write([]byte(payload))
	return hex.EncodeToString(mac.Sum(nil))
}

func publicOriginOf(c *gin.Context) string {
	if env := strings.TrimRight(strings.TrimSpace(os.Getenv("LJT_PUBLIC_ORIGIN")), "/"); env != "" {
		return env
	}
	scheme := "https"
	if proto := strings.TrimSpace(c.GetHeader("X-Forwarded-Proto")); proto != "" {
		scheme = strings.Split(proto, ",")[0]
	} else if c.Request.TLS == nil {
		host := strings.ToLower(c.Request.Host)
		if strings.HasPrefix(host, "127.0.0.1") || strings.HasPrefix(host, "localhost") {
			scheme = "http"
		}
	}
	host := strings.TrimSpace(c.Request.Host)
	if host == "" {
		host = "lj.xcxhy.xyz"
	}
	return scheme + "://" + host
}

// evaluateProofGeo 根据活动围栏核验拍摄定位是否在范围内（不阻断拍摄，如实写入防伪存证结论）。
func evaluateProofGeo(act *ActivityRow, lat, lng *float64) (verified bool, fenceName string, distM *float64) {
	if act == nil || lat == nil || lng == nil || len(act.Fences) == 0 {
		return false, "", nil
	}
	bestDist := math.MaxFloat64
	bestFence := act.Fences[0]
	for _, f := range act.Fences {
		d := HaversineMeters(*lat, *lng, f.Lat, f.Lng)
		if d < bestDist {
			bestDist = d
			bestFence = f
		}
	}
	if !math.IsInf(bestDist, 0) && !math.IsNaN(bestDist) {
		rounded := math.Round(bestDist*10) / 10
		distM = &rounded
		fenceName = bestFence.Name
		// 宽容 30m 手机室内漂移
		if bestDist <= float64(bestFence.RadiusM)+30 {
			verified = true
		}
	}
	return verified, fenceName, distM
}

// handleCreateCompletionProof 预签发一次性防伪溯源码（服务端权威授时 + 围栏核验），供水印相机绘制真二维码。
func (a *App) handleCreateCompletionProof(c *gin.Context) {
	rid := requestIDOf(c)
	u := currentUser(c)
	if u == nil {
		writeError(c, rid, errUnauth("UNAUTHORIZED", "请先登录"))
		return
	}
	id := strings.TrimSpace(c.Param("id"))
	var in struct {
		Lat   *float64 `json:"lat"`
		Lng   *float64 `json:"lng"`
		Place string   `json:"place"`
	}
	_ = c.ShouldBindJSON(&in)
	place := strings.TrimSpace(in.Place)
	if len([]rune(place)) > 160 {
		place = string([]rune(place)[:160])
	}
	var latPtr, lngPtr *float64
	if in.Lat != nil && validLat(*in.Lat) {
		v := *in.Lat
		latPtr = &v
	}
	if in.Lng != nil && validLng(*in.Lng) {
		v := *in.Lng
		lngPtr = &v
	}

	ctx := c.Request.Context()
	now := a.now()
	act, err := loadActivity(ctx, a.DB, id)
	if err != nil {
		writeError(c, rid, err)
		return
	}
	if act == nil || !act.canRunField(u) {
		if u.Role == RoleStudent {
			writeError(c, rid, errForbidden("你未获本场带队授权"))
		} else {
			writeError(c, rid, errNotFound("活动不存在或无权操作"))
		}
		return
	}
	if act.Status != "in" && act.Status != "out" {
		writeError(c, rid, errConflict("INVALID_STATE", "活动进行中才能签发完成照溯源码", map[string]any{"status": act.Status}))
		return
	}
	if place == "" {
		if act.Campus != "" && act.Place != "" {
			place = act.Campus + " · " + act.Place
		} else if act.Place != "" {
			place = act.Place
		} else {
			place = "活动现场"
		}
	}
	geoVerified, fenceName, distM := evaluateProofGeo(act, latPtr, lngPtr)
	traceCode := generateTraceCode(now, a.Loc)
	expiresAt := now.Add(10 * time.Minute)
	preSig := a.computeProofSignature(traceCode, act.ID, u.ID, now, latPtr, lngPtr, place, "")

	_, err = a.DB.Exec(ctx, `INSERT INTO completion_proofs
		(trace_code, activity_id, leader_id, leader_name, activity_title, college_name, server_at, expires_at, lat, lng, place, geo_verified, geo_distance_m, fence_name, signature)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15)`,
		traceCode, act.ID, u.ID, u.Name, act.Title, act.CollegeName, now, expiresAt, latPtr, lngPtr, place, geoVerified, distM, fenceName, preSig)
	if err != nil {
		writeError(c, rid, err)
		return
	}
	verifyURL := publicOriginOf(c) + "/api/v1/verify/" + traceCode
	writeJSON(c, http.StatusOK, map[string]any{
		"ok":             true,
		"trace_code":     traceCode,
		"verify_url":     verifyURL,
		"server_at":      FormatTime(now, a.Loc),
		"server_ms":      now.UnixMilli(),
		"place":          place,
		"geo_verified":   geoVerified,
		"fence_name":     fenceName,
		"geo_distance_m": distM,
		"leader_name":    u.Name,
		"activity_title": act.Title,
	})
}

type proofRecord struct {
	TraceCode     string
	ActivityID    string
	LeaderID      string
	LeaderName    string
	ActivityTitle string
	CollegeName   string
	ServerAt      time.Time
	SealedAt      *time.Time
	Lat, Lng      *float64
	Place         string
	GeoVerified   bool
	GeoDistanceM  *float64
	FenceName     string
	PhotoURL      string
	PhotoSHA256   string
	Signature     string
}

var verifyPageTpl = template.Must(template.New("verify").Parse(`<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1,viewport-fit=cover">
<title>{{if .Valid}}存证核验通过{{else}}存证核验失败{{end}} · PTU 劳纪通</title>
<style>
  *{box-sizing:border-box}
  body{margin:0;background:#f4f5f2;color:#111827;font-family:-apple-system,BlinkMacSystemFont,"PingFang SC","SF Pro Text","Microsoft YaHei",sans-serif;-webkit-font-smoothing:antialiased}
  .shell{max-width:480px;margin:0 auto;padding:18px 14px 36px}
  .banner{padding:18px 18px 16px;border-radius:18px;color:#fff;margin-bottom:14px;display:flex;align-items:center;gap:14px}
  .banner.ok{background:linear-gradient(135deg,#0f5d46 0%,#147a5c 100%);box-shadow:0 8px 24px rgba(15,93,70,.22)}
  .banner.bad{background:linear-gradient(135deg,#991b1b 0%,#be123c 100%);box-shadow:0 8px 24px rgba(153,27,27,.22)}
  .badgeIc{width:46px;height:46px;border-radius:14px;background:rgba(255,255,255,.18);display:flex;align-items:center;justify-content:center;font-size:24px;font-weight:700;flex:none}
  .banner h1{margin:0;font-size:18px;font-weight:700;line-height:1.3}
  .banner p{margin:4px 0 0;font-size:12.5px;opacity:.9}
  .card{background:#fff;border:1px solid #e6e6e0;border-radius:16px;padding:15px 16px;margin-bottom:12px}
  .card h2{margin:0 0 11px;font-size:14px;font-weight:680;color:#111827;display:flex;align-items:center;justify-content:space-between}
  .tag{font-size:11px;font-weight:600;padding:2px 8px;border-radius:99px;background:#ecfdf3;border:1px solid #bbf7d0;color:#166534}
  .tag.warn{background:#fef3c7;border-color:#fde68a;color:#92400e}
  .photo{display:block;width:100%;border-radius:12px;border:1px solid #e5e7eb;background:#111827}
  .photoTip{margin:9px 0 0;font-size:12px;color:#6b7280;line-height:1.5}
  .row{display:flex;gap:12px;padding:9px 0;border-top:1px solid #f2f2ee;font-size:13.5px;line-height:1.5}
  .row:first-of-type{border-top:0;padding-top:2px}
  .k{width:78px;flex:none;color:#6b7280}
  .v{flex:1;min-width:0;color:#111827;font-weight:520;overflow-wrap:anywhere}
  .mono{font-family:ui-monospace,SFMono-Regular,Menlo,Consolas,monospace;font-size:12px;color:#374151;word-break:break-all}
  .foot{text-align:center;font-size:11.5px;color:#9ca3af;margin-top:18px}
</style>
</head>
<body>
<div class="shell">
  {{if .Valid}}
  <div class="banner ok">
    <div class="badgeIc">✓</div>
    <div>
      <h1>核验通过 · 真实原图存证</h1>
      <p>PTU 劳纪通防伪溯源 · 服务端授时与图像指纹匹配</p>
    </div>
  </div>
  <div class="card">
    <h2>服务器存档原图 <span class="tag">原图未篡改</span></h2>
    <img class="photo" src="{{.PhotoURL}}" alt="现场存证原图">
    <p class="photoTip">请将上方服务器原图与待核验照片比对，若画面内容不一致即为二次修图伪造。</p>
  </div>
  <div class="card">
    <h2>现场存证信息</h2>
    <div class="row"><span class="k">溯源码</span><span class="v mono">{{.TraceCode}}</span></div>
    <div class="row"><span class="k">拍摄时间</span><span class="v">{{.ServerAtText}}（服务端授时）</span></div>
    <div class="row"><span class="k">活动名称</span><span class="v">{{.ActivityTitle}}{{if .CollegeName}} · {{.CollegeName}}{{end}}</span></div>
    <div class="row"><span class="k">拍摄人员</span><span class="v">{{.LeaderName}}（活动负责人）</span></div>
    <div class="row"><span class="k">拍摄地点</span><span class="v">{{.Place}}</span></div>
    {{if .CoordsText}}<div class="row"><span class="k">定位坐标</span><span class="v mono">{{.CoordsText}}</span></div>{{end}}
    <div class="row"><span class="k">围栏核验</span><span class="v">{{if .GeoVerified}}<span class="tag">✓ 位于签到范围内{{if .FenceName}}（{{.FenceName}}）{{end}}</span>{{else}}<span class="tag warn">{{.GeoNote}}</span>{{end}}</span></div>
  </div>
  <div class="card">
    <h2>防伪密码学指纹</h2>
    <div class="row"><span class="k">图像 SHA-256</span><span class="v mono">{{.PhotoSHA256}}</span></div>
    <div class="row"><span class="k">存证签章</span><span class="v mono">{{.SignatureShort}}</span></div>
  </div>
  {{else}}
  <div class="banner bad">
    <div class="badgeIc">✕</div>
    <div>
      <h1>核验未通过</h1>
      <p>{{.ErrorMsg}}</p>
    </div>
  </div>
  <div class="card">
    <div class="row"><span class="k">查询编号</span><span class="v mono">{{.TraceCode}}</span></div>
    <p class="photoTip">可能原因：该溯源码系伪造、输入有误，或存证文件已被篡改。请要求负责人重新通过劳纪通水印相机现场拍摄。</p>
  </div>
  {{end}}
  <div class="foot">PTU 劳纪通 · 校园公益劳动存证核验系统</div>
</div>
</body>
</html>`))

// handleVerifyProof 公开防伪核验接口：实时重算 HMAC 签章与磁盘原图 SHA-256，防止任何伪造或篡改。
func (a *App) handleVerifyProof(c *gin.Context) {
	code := strings.ToUpper(strings.TrimSpace(c.Param("code")))
	wantJSON := c.Query("format") == "json" || strings.Contains(c.GetHeader("Accept"), "application/json")

	renderInvalid := func(msg string) {
		if wantJSON {
			writeJSON(c, http.StatusNotFound, map[string]any{"valid": false, "trace_code": code, "message": msg})
			return
		}
		c.Header("Cache-Control", "no-store")
		c.Status(http.StatusNotFound)
		c.Header("Content-Type", "text/html; charset=utf-8")
		_ = verifyPageTpl.Execute(c.Writer, map[string]any{"Valid": false, "TraceCode": code, "ErrorMsg": msg})
	}

	if !safeTraceCode.MatchString(code) {
		renderInvalid("溯源码格式无效")
		return
	}
	var pr proofRecord
	var lat, lng, dist pgtype.Float8
	var sealedAt pgtype.Timestamptz
	err := a.DB.QueryRow(c.Request.Context(), `SELECT trace_code,activity_id,leader_id,leader_name,activity_title,college_name,server_at,sealed_at,lat,lng,place,geo_verified,geo_distance_m,fence_name,photo_url,photo_sha256,signature
		FROM completion_proofs WHERE trace_code=$1`, code).Scan(
		&pr.TraceCode, &pr.ActivityID, &pr.LeaderID, &pr.LeaderName, &pr.ActivityTitle, &pr.CollegeName,
		&pr.ServerAt, &sealedAt, &lat, &lng, &pr.Place, &pr.GeoVerified, &dist, &pr.FenceName,
		&pr.PhotoURL, &pr.PhotoSHA256, &pr.Signature,
	)
	if isNoRows(err) {
		renderInvalid("未查询到该溯源码对应的官方存证记录")
		return
	}
	if err != nil {
		renderInvalid("核验服务暂时不可用，请稍后重试")
		return
	}
	pr.SealedAt = tsPtr(sealedAt)
	pr.Lat, pr.Lng, pr.GeoDistanceM = f8Ptr(lat), f8Ptr(lng), f8Ptr(dist)
	if pr.SealedAt == nil || pr.PhotoURL == "" || pr.PhotoSHA256 == "" {
		renderInvalid("该溯源码尚未完成照片存证上传")
		return
	}
	expectedSig := a.computeProofSignature(pr.TraceCode, pr.ActivityID, pr.LeaderID, pr.ServerAt, pr.Lat, pr.Lng, pr.Place, pr.PhotoSHA256)
	if !hmac.Equal([]byte(expectedSig), []byte(pr.Signature)) {
		renderInvalid("防伪签章校验不通过，记录可能已被篡改")
		return
	}
	// 实时校验磁盘文件 SHA-256，防止文件被替换
	fileName := filepath.Base(pr.PhotoURL)
	if !safeCoverName.MatchString(fileName) {
		renderInvalid("存证文件异常")
		return
	}
	diskBytes, err := os.ReadFile(filepath.Join(completionUploadDir(), fileName))
	if err != nil {
		renderInvalid("存证原图缺失，无法核验")
		return
	}
	diskSum := sha256.Sum256(diskBytes)
	if hex.EncodeToString(diskSum[:]) != strings.ToLower(pr.PhotoSHA256) {
		renderInvalid("原图 SHA-256 指纹不匹配，文件疑似被篡改")
		return
	}

	coordsText := ""
	if pr.Lat != nil && pr.Lng != nil {
		coordsText = fmt.Sprintf("%.5f°N, %.5f°E", *pr.Lat, *pr.Lng)
	}
	geoNote := "未获取到定位坐标"
	if pr.Lat != nil && pr.Lng != nil {
		if pr.GeoDistanceM != nil {
			geoNote = fmt.Sprintf("距签到点约 %.0f 米", *pr.GeoDistanceM)
		} else {
			geoNote = "已记录定位坐标"
		}
	}
	serverAtText := pr.ServerAt.In(a.Loc).Format("2006-01-02 15:04:05")
	sigShort := pr.Signature
	if len(sigShort) > 32 {
		sigShort = sigShort[:32] + "…"
	}

	if wantJSON {
		writeJSON(c, http.StatusOK, map[string]any{
			"valid":          true,
			"trace_code":     pr.TraceCode,
			"activity_id":    pr.ActivityID,
			"activity_title": pr.ActivityTitle,
			"college_name":   pr.CollegeName,
			"leader_name":    pr.LeaderName,
			"server_at":      FormatTime(pr.ServerAt, a.Loc),
			"place":          pr.Place,
			"lat":            pr.Lat,
			"lng":            pr.Lng,
			"geo_verified":   pr.GeoVerified,
			"fence_name":     pr.FenceName,
			"geo_distance_m": pr.GeoDistanceM,
			"photo_url":      pr.PhotoURL,
			"photo_sha256":   pr.PhotoSHA256,
			"signature":      pr.Signature,
		})
		return
	}

	c.Header("Cache-Control", "no-store")
	c.Status(http.StatusOK)
	c.Header("Content-Type", "text/html; charset=utf-8")
	_ = verifyPageTpl.Execute(c.Writer, map[string]any{
		"Valid":          true,
		"TraceCode":      pr.TraceCode,
		"ServerAtText":   serverAtText,
		"ActivityTitle":  pr.ActivityTitle,
		"CollegeName":    pr.CollegeName,
		"LeaderName":     pr.LeaderName,
		"Place":          pr.Place,
		"CoordsText":     coordsText,
		"GeoVerified":    pr.GeoVerified,
		"FenceName":      pr.FenceName,
		"GeoNote":        geoNote,
		"PhotoURL":       pr.PhotoURL,
		"PhotoSHA256":    pr.PhotoSHA256,
		"SignatureShort": sigShort,
	})
}
