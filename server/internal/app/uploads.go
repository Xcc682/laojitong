package app

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgtype"
)

const maxCoverBytes = 5 << 20 // 5 MB

var safeCoverName = regexp.MustCompile(`^[A-Za-z0-9_-]+\.(jpg|png|webp)$`)

func coverUploadDir() string {
	if d := strings.TrimSpace(os.Getenv("LJT_UPLOAD_DIR")); d != "" {
		return filepath.Join(d, "covers")
	}
	return filepath.Join("..", ".tools", "uploads", "covers")
}

func validCoverURL(u string) bool {
	if len(u) > 500 || strings.Contains(u, "..") || strings.ContainsAny(u, "\r\n\t ") {
		return false
	}
	return strings.HasPrefix(u, "/api/v1/uploads/covers/") ||
		strings.HasPrefix(u, "/covers/") ||
		strings.HasPrefix(u, "/static/covers/") ||
		strings.HasPrefix(u, "https://") ||
		strings.HasPrefix(u, "http://")
}

func detectImageExt(head []byte) (string, string, bool) {
	if len(head) >= 3 && head[0] == 0xFF && head[1] == 0xD8 && head[2] == 0xFF {
		return ".jpg", "image/jpeg", true
	}
	if len(head) >= 8 && bytes.Equal(head[:8], []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A}) {
		return ".png", "image/png", true
	}
	if len(head) >= 12 && string(head[:4]) == "RIFF" && string(head[8:12]) == "WEBP" {
		return ".webp", "image/webp", true
	}
	return "", "", false
}

// handleUploadCover 接收活动封面图片（JPEG/PNG/WebP，≤5MB），校验证书魔数后落盘并返回可跨端访问的相对地址。
func (a *App) handleUploadCover(c *gin.Context) {
	rid := requestIDOf(c)
	u := currentUser(c)
	if u == nil || (u.Role != "admin" && u.Role != "host") {
		writeError(c, rid, errForbidden("仅管理员可上传活动照片"))
		return
	}
	if err := c.Request.ParseMultipartForm(maxCoverBytes + (1 << 20)); err != nil {
		writeError(c, rid, errValidation("file", "请选择有效的图片文件（不超过 5 MB）"))
		return
	}
	fh, err := c.FormFile("file")
	if err != nil {
		writeError(c, rid, errValidation("file", "请选择要上传的活动照片"))
		return
	}
	if fh.Size <= 0 || fh.Size > maxCoverBytes {
		writeError(c, rid, errValidation("file", "活动照片大小须在 5 MB 以内"))
		return
	}
	f, err := fh.Open()
	if err != nil {
		writeError(c, rid, errValidation("file", "读取图片失败，请重试"))
		return
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, maxCoverBytes+1))
	if err != nil || len(raw) == 0 || len(raw) > maxCoverBytes {
		writeError(c, rid, errValidation("file", "活动照片大小须在 5 MB 以内"))
		return
	}
	ext, _, ok := detectImageExt(raw)
	if !ok {
		writeError(c, rid, errValidation("file", "仅支持 JPG、PNG 或 WebP 格式的图片"))
		return
	}
	dir := coverUploadDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		writeError(c, rid, errInternal("创建上传目录失败"))
		return
	}
	name := newID("COV") + ext
	dst := filepath.Join(dir, name)
	if err := os.WriteFile(dst, raw, 0o644); err != nil {
		writeError(c, rid, errInternal("保存图片失败"))
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"ok":  true,
		"url": "/api/v1/uploads/covers/" + name,
	})
}

// handleGetCover 公开读取已上传的活动封面（<img>/<image> 标签无法附带 Authorization 头，文件名仅允许安全白名单）。
func (a *App) handleGetCover(c *gin.Context) {
	name := filepath.Base(strings.TrimSpace(c.Param("name")))
	if !safeCoverName.MatchString(name) {
		writeError(c, requestIDOf(c), errNotFound("图片不存在"))
		return
	}
	full := filepath.Join(coverUploadDir(), name)
	info, err := os.Stat(full)
	if err != nil || info.IsDir() {
		writeError(c, requestIDOf(c), errNotFound("图片不存在"))
		return
	}
	c.Header("Cache-Control", "public, max-age=86400")
	c.File(full)
}

func evidenceUploadDir() string {
	if d := strings.TrimSpace(os.Getenv("LJT_UPLOAD_DIR")); d != "" {
		return filepath.Join(d, "evidence")
	}
	return filepath.Join("..", ".tools", "uploads", "evidence")
}

func validEvidenceURL(u string) bool {
	if len(u) > 500 || strings.Contains(u, "..") || strings.ContainsAny(u, "\r\n\t ") {
		return false
	}
	return u == "/api/v1/uploads/evidence/"+filepath.Base(u) && safeCoverName.MatchString(filepath.Base(u))
}

// handleUploadEvidence 接收学生核对申请的现场证明照片（JPEG/PNG/WebP，≤5MB）。
func (a *App) handleUploadEvidence(c *gin.Context) {
	rid := requestIDOf(c)
	u := currentUser(c)
	if u == nil {
		writeError(c, rid, errUnauth("UNAUTHORIZED", "请先登录"))
		return
	}
	if u.Role != RoleStudent {
		writeError(c, rid, errForbidden("仅学生可上传证明照片"))
		return
	}
	if err := c.Request.ParseMultipartForm(maxCoverBytes + (1 << 20)); err != nil {
		writeError(c, rid, errValidation("file", "请选择有效的图片文件（不超过 5 MB）"))
		return
	}
	fh, err := c.FormFile("file")
	if err != nil {
		writeError(c, rid, errValidation("file", "请选择要上传的现场照片"))
		return
	}
	if fh.Size <= 0 || fh.Size > maxCoverBytes {
		writeError(c, rid, errValidation("file", "现场照片大小须在 5 MB 以内"))
		return
	}
	f, err := fh.Open()
	if err != nil {
		writeError(c, rid, errValidation("file", "读取图片失败，请重试"))
		return
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, maxCoverBytes+1))
	if err != nil || len(raw) == 0 || len(raw) > maxCoverBytes {
		writeError(c, rid, errValidation("file", "现场照片大小须在 5 MB 以内"))
		return
	}
	ext, _, ok := detectImageExt(raw)
	if !ok {
		writeError(c, rid, errValidation("file", "仅支持 JPG、PNG 或 WebP 格式的图片"))
		return
	}
	dir := evidenceUploadDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		writeError(c, rid, errInternal("创建上传目录失败"))
		return
	}
	name := "EVI-" + newToken() + ext
	if err := os.WriteFile(filepath.Join(dir, name), raw, 0o644); err != nil {
		writeError(c, rid, errInternal("保存图片失败"))
		return
	}
	if _, err := a.DB.Exec(c.Request.Context(), `INSERT INTO evidence_uploads (url,student_id) VALUES($1,$2)`, "/api/v1/uploads/evidence/"+name, u.ID); err != nil {
		_ = os.Remove(filepath.Join(dir, name))
		writeError(c, rid, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"ok": true, "url": "/api/v1/uploads/evidence/" + name,
	})
}

func (a *App) handleGetEvidence(c *gin.Context) {
	name := filepath.Base(strings.TrimSpace(c.Param("name")))
	if !safeCoverName.MatchString(name) {
		writeError(c, requestIDOf(c), errNotFound("图片不存在"))
		return
	}
	u := currentUser(c)
	var allowed bool
	err := a.DB.QueryRow(c.Request.Context(), `SELECT EXISTS(SELECT 1 FROM evidence_uploads x WHERE url=$1 AND
 (x.student_id=$2 OR EXISTS(SELECT 1 FROM records r JOIN activities a ON a.id=r.activity_id WHERE r.student_id=x.student_id
 AND (r.evidence_images ? x.url OR EXISTS(SELECT 1 FROM cases k WHERE k.record_id=r.id AND k.evidence_images ? x.url))
 AND (($3 AND (a.college_id=$4 OR $6)) OR ($5 AND a.owner_id=$2) OR EXISTS(SELECT 1 FROM activity_leaders al WHERE al.activity_id=a.id AND al.student_id=$2)))))`, "/api/v1/uploads/evidence/"+name, u.ID, u.canAudit(), u.CollegeID, u.Role == RoleHost, u.schoolAdmin()).Scan(&allowed)
	if err != nil {
		writeError(c, requestIDOf(c), err)
		return
	}
	if !allowed {
		writeError(c, requestIDOf(c), errNotFound("图片不存在"))
		return
	}
	full := filepath.Join(evidenceUploadDir(), name)
	info, err := os.Stat(full)
	if err != nil || info.IsDir() {
		writeError(c, requestIDOf(c), errNotFound("图片不存在"))
		return
	}
	c.Header("Cache-Control", "private, no-store")
	c.File(full)
}

func evidenceExists(url string) bool {
	if !validEvidenceURL(url) {
		return false
	}
	f, err := os.Stat(filepath.Join(evidenceUploadDir(), filepath.Base(url)))
	return err == nil && f.Mode().IsRegular() && f.Size() > 0
}

const maxCompletionPhotoBytes = 8 << 20 // 8 MB

func completionUploadDir() string {
	if d := strings.TrimSpace(os.Getenv("LJT_UPLOAD_DIR")); d != "" {
		return filepath.Join(d, "completions")
	}
	return filepath.Join("..", ".tools", "uploads", "completions")
}

// handleUploadCompletionPhoto 接收带队人拍摄并带水印的活动完成照片（JPEG/PNG/WebP，≤8MB），落盘并绑定活动记录。
func (a *App) handleUploadCompletionPhoto(c *gin.Context) {
	rid := requestIDOf(c)
	u := currentUser(c)
	if u == nil {
		writeError(c, rid, errUnauth("UNAUTHORIZED", "请先登录"))
		return
	}
	id := strings.TrimSpace(c.Param("id"))
	if id == "" {
		writeError(c, rid, errNotFound("活动不存在"))
		return
	}
	if err := c.Request.ParseMultipartForm(maxCompletionPhotoBytes + (1 << 20)); err != nil {
		writeError(c, rid, errValidation("file", "请选择有效的现场照片（不超过 8 MB）"))
		return
	}
	fh, err := c.FormFile("file")
	if err != nil {
		writeError(c, rid, errValidation("file", "请先拍摄完成照片"))
		return
	}
	if fh.Size <= 0 || fh.Size > maxCompletionPhotoBytes {
		writeError(c, rid, errValidation("file", "现场照片大小须在 8 MB 以内"))
		return
	}
	f, err := fh.Open()
	if err != nil {
		writeError(c, rid, errValidation("file", "读取照片失败，请重试"))
		return
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, maxCompletionPhotoBytes+1))
	if err != nil || len(raw) == 0 || len(raw) > maxCompletionPhotoBytes {
		writeError(c, rid, errValidation("file", "现场照片大小须在 8 MB 以内"))
		return
	}
	ext, _, ok := detectImageExt(raw)
	if !ok {
		writeError(c, rid, errValidation("file", "仅支持 JPG、PNG 或 WebP 格式的图片"))
		return
	}
	traceCode := strings.ToUpper(strings.TrimSpace(c.PostForm("trace_code")))
	place := strings.TrimSpace(c.PostForm("place"))
	if len([]rune(place)) > 160 {
		place = string([]rune(place)[:160])
	}
	var latPtr, lngPtr *float64
	if rawLat := strings.TrimSpace(c.PostForm("lat")); rawLat != "" {
		if v, err := parseQueryFloat(rawLat); err == nil && validLat(v) {
			latPtr = &v
		}
	}
	if rawLng := strings.TrimSpace(c.PostForm("lng")); rawLng != "" {
		if v, err := parseQueryFloat(rawLng); err == nil && validLng(v) {
			lngPtr = &v
		}
	}

	ctx := c.Request.Context()
	now := a.now()
	tx, err := a.DB.Begin(ctx)
	if err != nil {
		writeError(c, rid, err)
		return
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `SELECT id FROM activities WHERE id=$1 FOR UPDATE`, id); err != nil {
		writeError(c, rid, err)
		return
	}
	act, err := loadActivity(ctx, tx, id)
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
		writeError(c, rid, errConflict("INVALID_STATE", "活动进行中才能上传完成照片", map[string]any{"status": act.Status}))
		return
	}
	if act.Status == "out" && strings.TrimSpace(act.CompletionPhotoURL) != "" {
		writeError(c, rid, errConflict("PHOTO_SEALED", "本场完成照已防伪存证，不可重复覆盖", nil))
		return
	}

	proofTime := now
	var geoVerified bool
	var fenceName string
	var distM *float64
	hasPendingProof := false

	if traceCode != "" {
		if !safeTraceCode.MatchString(traceCode) {
			writeError(c, rid, errValidation("trace_code", "溯源码格式不正确，请重新拍摄"))
			return
		}
		var pActID, pLeaderID, pPlace, pFence string
		var pServerAt, pExpiresAt time.Time
		var pSealed pgtype.Timestamptz
		var pLat, pLng, pDist pgtype.Float8
		var pGeoOK bool
		err := tx.QueryRow(ctx, `SELECT activity_id, leader_id, server_at, expires_at, sealed_at, lat, lng, place, geo_verified, geo_distance_m, fence_name
			FROM completion_proofs WHERE trace_code=$1 FOR UPDATE`, traceCode).Scan(
			&pActID, &pLeaderID, &pServerAt, &pExpiresAt, &pSealed, &pLat, &pLng, &pPlace, &pGeoOK, &pDist, &pFence,
		)
		if isNoRows(err) || pActID != act.ID || pLeaderID != u.ID {
			writeError(c, rid, errConflict("INVALID_PROOF", "防伪溯源码无效，请重新通过水印相机拍摄", nil))
			return
		}
		if err != nil {
			writeError(c, rid, err)
			return
		}
		if pSealed.Valid {
			writeError(c, rid, errConflict("PROOF_ALREADY_USED", "该溯源码已存证，请重新拍摄新照片", nil))
			return
		}
		if now.After(pExpiresAt) {
			writeError(c, rid, errConflict("PROOF_EXPIRED", "拍摄凭证已超时，请重新拍摄", nil))
			return
		}
		// 严格使用服务端签发时的权威时间与定位，防止客户端篡改
		proofTime = pServerAt
		if pPlace != "" {
			place = pPlace
		}
		latPtr, lngPtr = f8Ptr(pLat), f8Ptr(pLng)
		geoVerified, fenceName, distM = pGeoOK, pFence, f8Ptr(pDist)
		hasPendingProof = true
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
	if !hasPendingProof {
		traceCode = generateTraceCode(now, a.Loc)
		geoVerified, fenceName, distM = evaluateProofGeo(act, latPtr, lngPtr)
	}

	dir := completionUploadDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		writeError(c, rid, errInternal("创建上传目录失败"))
		return
	}
	sum := sha256.Sum256(raw)
	photoSHA := hex.EncodeToString(sum[:])
	name := newID("CMP") + ext
	dst := filepath.Join(dir, name)
	if err := os.WriteFile(dst, raw, 0o644); err != nil {
		writeError(c, rid, errInternal("保存照片失败"))
		return
	}
	photoURL := "/api/v1/uploads/completions/" + name
	finalSig := a.computeProofSignature(traceCode, act.ID, u.ID, proofTime, latPtr, lngPtr, place, photoSHA)

	if hasPendingProof {
		if _, err := tx.Exec(ctx, `UPDATE completion_proofs SET photo_url=$2, photo_sha256=$3, signature=$4, sealed_at=$5 WHERE trace_code=$1`,
			traceCode, photoURL, photoSHA, finalSig, now); err != nil {
			_ = os.Remove(dst)
			writeError(c, rid, err)
			return
		}
	} else {
		if _, err := tx.Exec(ctx, `INSERT INTO completion_proofs
			(trace_code, activity_id, leader_id, leader_name, activity_title, college_name, server_at, expires_at, lat, lng, place, geo_verified, geo_distance_m, fence_name, photo_url, photo_sha256, signature, sealed_at)
			VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18)`,
			traceCode, act.ID, u.ID, u.Name, act.Title, act.CollegeName, proofTime, now.Add(10*time.Minute), latPtr, lngPtr, place, geoVerified, distM, fenceName, photoURL, photoSHA, finalSig, now); err != nil {
			_ = os.Remove(dst)
			writeError(c, rid, err)
			return
		}
	}

	if _, err := tx.Exec(ctx, `UPDATE activities SET completion_photo_url=$2, completion_photo_at=$3, completion_photo_place=$4, completion_photo_lat=$5, completion_photo_lng=$6, completion_photo_by=$7, completion_trace_code=$8, completion_photo_sha256=$9, updated_at=$10, version=version+1 WHERE id=$1`,
		id, photoURL, proofTime, place, latPtr, lngPtr, u.Name, traceCode, photoSHA, now); err != nil {
		_ = os.Remove(dst)
		writeError(c, rid, err)
		return
	}
	auditPayload, _ := json.Marshal(map[string]any{"url": photoURL, "trace_code": traceCode, "sha256": photoSHA, "place": place, "geo_verified": geoVerified})
	if _, err := tx.Exec(ctx, `INSERT INTO audit_logs (at,actor_id,actor_name,action,object_type,object_id,detail,request_id) VALUES($1,$2,$3,'activity_completion_photo','activity',$4,$5::jsonb,$6)`,
		now, u.ID, u.Name, id, string(auditPayload), rid); err != nil {
		_ = os.Remove(dst)
		writeError(c, rid, err)
		return
	}
	updated, err := loadActivity(ctx, tx, id)
	if err != nil {
		_ = os.Remove(dst)
		writeError(c, rid, err)
		return
	}
	count, _ := activeEnrollmentCount(ctx, tx, id)
	pending, _ := pendingEnrollmentCount(ctx, tx, id)
	ev, _ := viewerEnrollmentView(ctx, tx, id, u)
	if err := tx.Commit(ctx); err != nil {
		_ = os.Remove(dst)
		writeError(c, rid, err)
		return
	}
	writeJSON(c, http.StatusOK, map[string]any{
		"ok":           true,
		"url":          photoURL,
		"at":           FormatTime(proofTime, a.Loc),
		"place":        place,
		"by":           u.Name,
		"trace_code":   traceCode,
		"verify_url":   publicOriginOf(c) + "/api/v1/verify/" + traceCode,
		"photo_sha256": photoSHA,
		"geo_verified": geoVerified,
		"version":      updated.Version,
		"activity":     buildActivityJSON(updated, u, count, pending, ev, now, a.Loc),
	})
}

func (a *App) handleGetCompletionPhoto(c *gin.Context) {
	name := filepath.Base(strings.TrimSpace(c.Param("name")))
	if !safeCoverName.MatchString(name) {
		writeError(c, requestIDOf(c), errNotFound("图片不存在"))
		return
	}
	full := filepath.Join(completionUploadDir(), name)
	info, err := os.Stat(full)
	if err != nil || info.IsDir() {
		writeError(c, requestIDOf(c), errNotFound("图片不存在"))
		return
	}
	c.Header("Cache-Control", "public, max-age=86400")
	c.File(full)
}
