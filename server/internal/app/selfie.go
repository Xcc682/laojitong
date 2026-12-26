package app

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/jpeg"
	"io"
	"net/http"

	pigo "github.com/esimov/pigo/pkg"
	"github.com/gin-gonic/gin"
	"golang.org/x/image/draw"
)

var faceDetector = pigo.UnpackCascade()
var selfieWorkers = make(chan struct{}, 2)

// 只检查画面中的单人正脸，不建立人脸特征库。只保留去除原图元数据的头像。
func selfieThumbnail(raw []byte) ([]byte, error) {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || (format != "jpeg" && format != "png") || min(cfg.Width, cfg.Height) < 160 || int64(cfg.Width)*int64(cfg.Height) > 12_000_000 {
		return nil, errValidation("file", "照片无效，请重新拍摄")
	}
	src, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, errValidation("file", "照片无法读取，请重拍")
	}
	side := min(cfg.Width, cfg.Height)
	top := image.Pt((cfg.Width-side)/2, (cfg.Height-side)/2)
	crop := image.Rectangle{Min: top, Max: top.Add(image.Pt(side, side))}
	const size = 320
	dst := image.NewRGBA(image.Rect(0, 0, size, size))
	draw.ApproxBiLinear.Scale(dst, dst.Bounds(), src, crop, draw.Src, nil)
	cp := pigo.CascadeParams{MinSize: 54, MaxSize: size, ShiftFactor: 0.08, ScaleFactor: 1.1,
		ImageParams: pigo.ImageParams{Pixels: pigo.RgbToGrayscale(dst), Rows: size, Cols: size, Dim: size}}
	faces := faceDetector.ClusterDetections(faceDetector.RunClassifier(&cp, 0), 0.2)
	count, centered := 0, false
	for _, face := range faces {
		if face.Q < 5 {
			continue
		}
		count++
		centered = face.Scale >= 85 && face.Row >= 70 && face.Row <= 246 && face.Col >= 75 && face.Col <= 245
	}
	if count > 1 {
		return nil, errValidation("file", "画面中有多人，请单独自拍")
	}
	if !centered {
		return nil, errValidation("file", "请将正脸对准取景框，保持光线充足")
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: 82}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func (a *App) uploadSelfie(c *gin.Context) {
	u := currentUser(c)
	fail := func(err error) { writeError(c, requestIDOf(c), err) }
	if u.IsDemo || u.Role != RoleStudent {
		fail(errForbidden("请使用个人学生账号"))
		return
	}
	if u.HasSelfie && u.SessionClient == "mini" && u.WechatBound {
		fail(errForbidden("请先验证微信"))
		return
	}
	n, err := countPunchChallenges.Run(c.Request.Context(), a.RDB, []string{a.Cfg.RedisPrefix + "selfie:limit:" + u.ID}).Int()
	if err != nil {
		fail(errCodeService())
		return
	}
	if n > 12 {
		fail(errTooMany("拍摄频繁，请稍后重试", 60))
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 6<<20)
	file, _, err := c.Request.FormFile("file")
	if err != nil {
		fail(errValidation("file", "请拍摄 6 MB 以内的照片"))
		return
	}
	defer file.Close()
	select {
	case selfieWorkers <- struct{}{}:
		defer func() { <-selfieWorkers }()
	default:
		fail(errTooMany("请稍后重试", 2))
		return
	}
	raw, err := io.ReadAll(file)
	if err != nil {
		fail(errValidation("file", "照片读取失败，请重拍"))
		return
	}
	thumb, err := selfieThumbnail(raw)
	if err != nil {
		fail(err)
		return
	}
	_, err = a.DB.Exec(c.Request.Context(), `INSERT INTO student_profiles(user_id,avatar_jpeg) VALUES ($1,$2)
 ON CONFLICT(user_id) DO UPDATE SET avatar_jpeg=excluded.avatar_jpeg,updated_at=now()`, u.ID, thumb)
	if err != nil {
		fail(err)
		return
	}
	c.JSON(200, gin.H{"ok": true})
}

func (a *App) getSelfie(c *gin.Context) {
	var data []byte
	err := a.DB.QueryRow(c.Request.Context(), `SELECT avatar_jpeg FROM student_profiles WHERE user_id=$1`, currentUser(c).ID).Scan(&data)
	if isNoRows(err) {
		err = errNotFound("尚未拍摄头像")
	}
	if err != nil {
		writeError(c, requestIDOf(c), err)
		return
	}
	c.Header("Cache-Control", "private, no-store")
	c.JSON(200, gin.H{"avatar": "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(data)})
}

// 仅对已通过活动权限校验的列表批量加载缩略图，不为任意学号提供头像查询。
// 不改变现有报名 ID，也不把 student_id 或自拍原图带到待审列表。
func (r *readCtx) attachReviewAvatars(items []map[string]any, ids []string) error {
	r.c.Header("Cache-Control", "private, no-store")
	if len(ids) == 0 {
		return nil
	}
	rows, err := r.tx.Query(r.ctx(), `SELECT user_id, avatar_jpeg FROM student_profiles WHERE user_id=ANY($1)`, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	avatars := make(map[string]string)
	for rows.Next() {
		var id string
		var raw []byte
		if err := rows.Scan(&id, &raw); err != nil {
			return err
		}
		src, err := jpeg.Decode(bytes.NewReader(raw))
		if err != nil {
			continue
		}
		small := image.NewRGBA(image.Rect(0, 0, 84, 84))
		draw.ApproxBiLinear.Scale(small, small.Bounds(), src, src.Bounds(), draw.Src, nil)
		var buf bytes.Buffer
		if err := jpeg.Encode(&buf, small, &jpeg.Options{Quality: 80}); err == nil {
			avatars[id] = "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for i, id := range ids {
		if avatar := avatars[id]; avatar != "" {
			items[i]["avatar"] = avatar
		}
	}
	return nil
}
