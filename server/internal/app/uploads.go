package app

import (
	"bytes"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/gin-gonic/gin"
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
 AND (($3 AND a.college_id=$4) OR ($5 AND a.owner_id=$2) OR EXISTS(SELECT 1 FROM activity_leaders al WHERE al.activity_id=a.id AND al.student_id=$2)))))`, "/api/v1/uploads/evidence/"+name, u.ID, u.canAudit(), u.CollegeID, u.Role == RoleHost).Scan(&allowed)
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
