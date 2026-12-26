package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
)

const ctxUserKey = "ljt.user"
const ctxReqIDKey = "ljt.request_id"

// Router 构建 Gin 路由，所有接口统一挂在 /api/v1 下。
func (a *App) Router() *gin.Engine {
	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	r.Use(gin.Recovery())
	r.Use(a.requestIDMiddleware())
	r.Use(a.corsMiddleware())

	api := r.Group("/api/v1")
	api.GET("/health", a.handleHealth)
	api.POST("/sessions/wechat", a.write(false, a.wechatSession))
	api.POST("/sessions", a.write(false, a.handleSession))
	api.GET("/auth/meta", a.txRead((*readCtx).authMeta))
	api.GET("/auth/parse-student-id", a.txRead((*readCtx).parseStudentID))
	api.POST("/auth/register", a.write(false, a.handleRegister))
	// 高德 JS API 2.0 安全密钥代理（浏览器通过 serviceHost 调用，不需要登录态；仅 GET）。
	api.GET("/_AMapService/*path", a.handleAMapProxy)
	// 已上传的活动封面、完成现场照与公开防伪溯源核验（扫码即验真，无需登录）。
	api.GET("/uploads/covers/:name", a.handleGetCover)
	api.GET("/uploads/completions/:name", a.handleGetCompletionPhoto)
	api.GET("/verify/:code", a.handleVerifyProof)

	auth := api.Group("")
	auth.Use(a.authMiddleware())
	auth.GET("/uploads/evidence/:name", a.handleGetEvidence)
	auth.DELETE("/sessions/current", func(c *gin.Context) {
		if _, err := a.DB.Exec(c.Request.Context(), `DELETE FROM sessions WHERE token=$1 AND user_id=$2`, bearerToken(c), currentUser(c).ID); err != nil {
			writeError(c, requestIDOf(c), err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"ok": true})
	})
	auth.POST("/me/selfie", a.uploadSelfie)
	auth.GET("/me/selfie", a.getSelfie)
	auth.POST("/me/wechat", a.write(true, a.bindWechat))
	auth.GET("/me", a.handleMe)
	auth.GET("/state", a.txRead(func(r *readCtx) (any, error) { return r.buildState() }))
	auth.GET("/my-history", a.txRead((*readCtx).myHistory))
	auth.GET("/my-led-activities", a.txRead((*readCtx).myLedActivities))
	auth.GET("/maps/config", a.handleMapConfig)
	auth.GET("/maps/search", a.handleMapSearch)
	auth.GET("/maps/regeo", a.handleMapRegeo)

	auth.POST("/activities", a.write(true, a.createActivity))
	auth.GET("/audience/options", a.txRead((*readCtx).audienceOptions))
	auth.POST("/activities/:id/import-participants", a.write(true, a.handleImportParticipants))
	auth.POST("/uploads/cover", a.handleUploadCover)
	auth.POST("/uploads/evidence", a.handleUploadEvidence)
	auth.POST("/activities/:id/completion-proof", a.handleCreateCompletionProof)
	auth.POST("/activities/:id/completion-photo", a.handleUploadCompletionPhoto)
	auth.PATCH("/activities/:id", a.write(true, a.patchActivity))
	auth.PUT("/activities/:id/leader", a.write(true, a.assignLeader))
	auth.POST("/activities/:id/actions", a.write(true, a.activityAction))
	auth.GET("/activities/:id/fences", a.txRead((*readCtx).activityFences))
	auth.GET("/activities/:id/roster", a.txRead((*readCtx).activityRoster))
	auth.GET("/activities/:id/cases", a.txRead((*readCtx).activityCases))
	auth.GET("/activities/:id/applications", a.txRead((*readCtx).applications))
	auth.POST("/activities/:id/applications/:eid", a.write(true, a.reviewEnrollment))
	auth.PUT("/activities/:id/enrollment", a.write(true, a.enrollment))
	auth.POST("/activities/:id/rounds", a.write(true, a.createRound))
	auth.POST("/attendance/challenge", a.attendanceChallenge)
	auth.POST("/attendance/submit", a.write(true, a.attendanceSubmit))
	auth.POST("/activities/:id/attendance", a.write(true, a.attendance))
	auth.POST("/activities/:id/completion", a.write(true, a.completion))

	auth.POST("/records/:id/case", a.write(true, a.caseAction))

	auth.POST("/decisions/preview", a.txRead(a.decisionPreview))
	auth.POST("/decisions", a.write(true, a.decisions))
	auth.POST("/credits", a.write(true, a.credits))

	auth.GET("/reports/terms", a.handleReportTerms)
	auth.GET("/reports/activities", a.handleReportActivities)
	auth.GET("/reports/dashboard", a.handleReportDashboard)

	r.NoRoute(func(c *gin.Context) {
		writeError(c, requestIDOf(c), errNotFound("接口不存在"))
	})
	return r
}

func (a *App) requestIDMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		rid := strings.TrimSpace(c.GetHeader("X-Request-Id"))
		if rid == "" || len(rid) > 64 {
			rid = newID("REQ")
		}
		c.Set(ctxReqIDKey, rid)
		c.Header("X-Request-Id", rid)
		c.Next()
	}
}

func (a *App) corsMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		origin := c.GetHeader("Origin")
		allow := ""
		if a.Cfg.CORSOrigins == "*" {
			if origin != "" {
				allow = origin
			} else {
				allow = "*"
			}
		} else if origin != "" {
			for _, o := range strings.Split(a.Cfg.CORSOrigins, ",") {
				if strings.TrimSpace(o) == origin || strings.TrimSpace(o) == "*" {
					allow = origin
					break
				}
			}
		}
		if allow != "" {
			c.Header("Access-Control-Allow-Origin", allow)
			c.Header("Vary", "Origin")
		}
		c.Header("Access-Control-Allow-Methods", "GET,POST,PUT,PATCH,DELETE,OPTIONS")
		c.Header("Access-Control-Allow-Headers", "Content-Type,Authorization,Idempotency-Key,X-Request-Id,X-Device-Id,X-Student-Client")
		c.Header("Access-Control-Expose-Headers", "X-Request-Id,X-Export-Batch,X-Export-Rows,Idempotent-Replayed,Content-Disposition")
		c.Header("Access-Control-Max-Age", "86400")
		if c.Request.Method == http.MethodOptions {
			c.AbortWithStatus(http.StatusNoContent)
			return
		}
		c.Next()
	}
}

func requestIDOf(c *gin.Context) string {
	if v, ok := c.Get(ctxReqIDKey); ok {
		if s, ok := v.(string); ok {
			return s
		}
	}
	return ""
}

func currentUser(c *gin.Context) *User {
	if v, ok := c.Get(ctxUserKey); ok {
		if u, ok := v.(*User); ok {
			return u
		}
	}
	return nil
}

func (a *App) loadUserByToken(ctx context.Context, token string) (*User, error) {
	if token == "" {
		return nil, nil
	}
	var u User
	err := a.DB.QueryRow(ctx, `SELECT u.id,u.account,u.name,u.role,u.college_id,COALESCE(c.name,''),COALESCE(col.name,''),u.is_demo,p.user_id IS NOT NULL,p.wechat_id_hash IS NOT NULL,s.student_client,s.created_at
		FROM sessions s JOIN enabled_users u ON u.id=s.user_id LEFT JOIN student_profiles p ON p.user_id=u.id LEFT JOIN classes c ON c.id=u.class_id LEFT JOIN colleges col ON col.id=u.college_id
		WHERE s.token=$1 AND s.expires_at > $2`, token, a.now()).Scan(&u.ID, &u.Account, &u.Name, &u.Role, &u.CollegeID, &u.ClassName, &u.CollegeName, &u.IsDemo, &u.HasSelfie, &u.WechatBound, &u.SessionClient, &u.SessionCreated)
	if isNoRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &u, nil
}

func bearerToken(c *gin.Context) string {
	h := strings.TrimSpace(c.GetHeader("Authorization"))
	if len(h) > 7 && strings.EqualFold(h[:7], "Bearer ") {
		return strings.TrimSpace(h[7:])
	}
	return ""
}

func (a *App) authMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		rid := requestIDOf(c)
		u, err := a.loadUserByToken(c.Request.Context(), bearerToken(c))
		if err != nil {
			log.Printf("[%s] auth error: %v", rid, err)
			writeError(c, rid, errInternal("服务暂时不可用，请稍后重试"))
			return
		}
		if u == nil {
			writeError(c, rid, errUnauth("UNAUTHENTICATED", "未登录或登录已失效，请重新登录"))
			return
		}
		if u.Role == RoleStudent && !u.IsDemo && u.SessionClient != "" && (!u.HasSelfie || u.SessionClient == "mini") {
			switch c.FullPath() {
			case "/api/v1/me", "/api/v1/me/selfie", "/api/v1/me/wechat", "/api/v1/sessions/current":
			default:
				writeError(c, rid, errConflict("PROFILE_REQUIRED", "请先完善个人信息", nil))
				return
			}
		}
		c.Set(ctxUserKey, u)
		c.Next()
	}
}

func sha256hex(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

func writeError(c *gin.Context, rid string, err error) {
	var ae *APIError
	if !errors.As(err, &ae) {
		log.Printf("[%s] internal error: %v", rid, err)
		ae = errInternal("服务器处理失败，请稍后重试")
	}
	body := map[string]any{
		"code":       ae.Code,
		"message":    ae.Message,
		"request_id": rid,
	}
	if ae.Field != "" {
		body["field"] = ae.Field
	}
	for k, v := range ae.Extra {
		body[k] = v
	}
	c.AbortWithStatusJSON(ae.Status, body)
}

func writeJSON(c *gin.Context, status int, body any) {
	b, err := json.Marshal(body)
	if err != nil {
		writeError(c, requestIDOf(c), err)
		return
	}
	c.Data(status, "application/json; charset=utf-8", b)
}

// writeCtx 是一次写请求（单事务 + 幂等键）的上下文。
type writeCtx struct {
	*App
	c         *gin.Context
	tx        pgx.Tx
	now       time.Time
	user      *User
	requestID string
	key       string
	body      []byte
	term      *Term
	// afterError 在写事务回滚后执行（不随请求取消），用于保留本次事务内已做的系统兜底（如到期待审收尾）；
	// 业务写入仍随事务完整回滚。
	afterError func(context.Context)
}

func (w *writeCtx) ctx() context.Context { return w.c.Request.Context() }

func (w *writeCtx) bind(dst any) error {
	if len(bytes.TrimSpace(w.body)) == 0 {
		return errValidation("body", "请求体不能为空")
	}
	if err := json.Unmarshal(w.body, dst); err != nil {
		return errValidation("body", "请求体格式不正确：%s", friendlyJSONErr(err))
	}
	return nil
}

func (w *writeCtx) bindOptional(dst any) error {
	if len(bytes.TrimSpace(w.body)) == 0 {
		return nil
	}
	if err := json.Unmarshal(w.body, dst); err != nil {
		return errValidation("body", "请求体格式不正确：%s", friendlyJSONErr(err))
	}
	return nil
}

func (w *writeCtx) audit(action, objType, objID string, detail map[string]any) {
	if err := writeAudit(w.ctx(), w.tx, w.now, w.user.ID, w.user.Name, action, objType, objID, detail, w.requestID); err != nil {
		log.Printf("[%s] audit log error: %v", w.requestID, err)
	}
}

func (w *writeCtx) currentTerm() (*Term, error) {
	if w.term != nil {
		return w.term, nil
	}
	t, err := w.App.currentTerm(w.ctx(), w.tx)
	if err != nil {
		return nil, err
	}
	w.term = t
	return t, nil
}

func friendlyJSONErr(err error) string {
	var ute *json.UnmarshalTypeError
	if errors.As(err, &ute) {
		if ute.Field != "" {
			return "字段 " + ute.Field + " 类型不正确"
		}
		return "字段类型不正确"
	}
	return "JSON 解析失败"
}

// write 包装写请求：鉴权用户已由中间件注入；全部写操作在单事务中完成并带 Idempotency-Key 幂等。
func (a *App) write(requireKey bool, fn func(w *writeCtx) (any, error)) gin.HandlerFunc {
	return func(c *gin.Context) {
		rid := requestIDOf(c)
		user := currentUser(c)
		key := strings.TrimSpace(c.GetHeader("Idempotency-Key"))
		if requireKey && key == "" {
			writeError(c, rid, errValidation("Idempotency-Key", "缺少 Idempotency-Key 请求头，所有写请求必须携带唯一请求键"))
			return
		}
		if len(key) > 200 {
			writeError(c, rid, errValidation("Idempotency-Key", "Idempotency-Key 过长（最多 200 字符）"))
			return
		}
		raw, err := io.ReadAll(io.LimitReader(c.Request.Body, 2<<20))
		if err != nil {
			writeError(c, rid, errValidation("body", "无法读取请求体"))
			return
		}
		ctx := c.Request.Context()
		tx, err := a.DB.Begin(ctx)
		if err != nil {
			writeError(c, rid, err)
			return
		}
		defer tx.Rollback(ctx)
		account := "anon"
		if user != nil {
			account = user.ID
		}
		endpoint := c.Request.Method + " " + c.FullPath()
		bodyHash := sha256hex(endpoint + "\n" + string(raw))
		if strings.HasSuffix(endpoint, "/attendance") || strings.HasSuffix(endpoint, "/attendance/submit") {
			bodyHash = sha256hex(bodyHash + "\n" + c.Param("id") + "\n" + punchBinding(c))
		}
		// 登录凭证不可经幂等缓存重放，绑定和签到回执仅限原会话。
		if strings.HasSuffix(endpoint, "/me/wechat") {
			bodyHash = sha256hex(bodyHash + bearerToken(c))
		}
		useKey := key != "" && !strings.HasSuffix(endpoint, "/sessions/wechat")
		if useKey {
			tag, err := tx.Exec(ctx, `INSERT INTO request_keys(account_id,key,endpoint,request_hash,status_code,created_at) VALUES($1,$2,$3,$4,0,$5) ON CONFLICT (account_id,key) DO NOTHING`,
				account, key, endpoint, bodyHash, a.now())
			if err != nil {
				writeError(c, rid, err)
				return
			}
			if tag.RowsAffected() == 0 {
				var storedHash string
				var status int
				var resp []byte
				err := tx.QueryRow(ctx, `SELECT request_hash,status_code,response FROM request_keys WHERE account_id=$1 AND key=$2`, account, key).Scan(&storedHash, &status, &resp)
				if err != nil {
					writeError(c, rid, err)
					return
				}
				if storedHash != bodyHash {
					writeError(c, rid, errConflict("IDEMPOTENCY_KEY_REUSED", "该 Idempotency-Key 已用于不同的请求内容，请更换请求键后重试", nil))
					return
				}
				if status == 0 || len(resp) == 0 {
					writeError(c, rid, errConflict("REQUEST_IN_PROGRESS", "相同请求键的请求正在处理中，请稍后重试", nil))
					return
				}
				_ = tx.Commit(ctx)
				c.Header("Idempotent-Replayed", "true")
				c.Data(status, "application/json; charset=utf-8", resp)
				return
			}
		}
		w := &writeCtx{App: a, c: c, tx: tx, now: a.now(), user: user, requestID: rid, key: key, body: raw}
		resp, ferr := fn(w)
		if ferr != nil {
			if w.afterError != nil {
				_ = tx.Rollback(ctx)
				w.afterError(ctx)
			}
			writeError(c, rid, ferr)
			return
		}
		if resp == nil {
			resp = map[string]any{"ok": true}
		}
		b, err := json.Marshal(resp)
		if err != nil {
			writeError(c, rid, err)
			return
		}
		if useKey {
			if _, err := tx.Exec(ctx, `UPDATE request_keys SET status_code=200, response=$3::jsonb WHERE account_id=$1 AND key=$2`, account, key, string(b)); err != nil {
				writeError(c, rid, err)
				return
			}
		}
		if err := tx.Commit(ctx); err != nil {
			writeError(c, rid, err)
			return
		}
		c.Data(http.StatusOK, "application/json; charset=utf-8", b)
	}
}

// readCtx 是只读（或带结场副作用的读）请求上下文。
type readCtx struct {
	*App
	c         *gin.Context
	tx        pgx.Tx
	now       time.Time
	user      *User
	requestID string
	body      []byte
}

func (r *readCtx) ctx() context.Context { return r.c.Request.Context() }

func (r *readCtx) bind(dst any) error {
	if len(bytes.TrimSpace(r.body)) == 0 {
		return errValidation("body", "请求体不能为空")
	}
	if err := json.Unmarshal(r.body, dst); err != nil {
		return errValidation("body", "请求体格式不正确：%s", friendlyJSONErr(err))
	}
	return nil
}

// txRead 包装读请求（开启事务，允许调用结场函数）。
func (a *App) txRead(fn func(r *readCtx) (any, error)) gin.HandlerFunc {
	return func(c *gin.Context) {
		rid := requestIDOf(c)
		ctx := c.Request.Context()
		tx, err := a.DB.Begin(ctx)
		if err != nil {
			writeError(c, rid, err)
			return
		}
		defer tx.Rollback(ctx)
		raw, _ := io.ReadAll(io.LimitReader(c.Request.Body, 2<<20))
		r := &readCtx{App: a, c: c, tx: tx, now: a.now(), user: currentUser(c), requestID: rid, body: raw}
		resp, ferr := fn(r)
		if ferr != nil {
			// 读事务内可能已执行到期收尾（finalizeDue：结场、待审申请转 expired 等系统兜底）。
			// 仅当拒绝来自可预期的业务错误（*APIError）时才提交这些系统兜底；若 finalizeDue 自身
			// 或查询出现内部错误，整个事务回滚，避免把只完成一半的结场/收尾写入数据库。
			var apiErr *APIError
			if errors.As(ferr, &apiErr) {
				_ = tx.Commit(ctx)
			}
			writeError(c, rid, ferr)
			return
		}
		if err := tx.Commit(ctx); err != nil {
			writeError(c, rid, err)
			return
		}
		writeJSON(c, http.StatusOK, resp)
	}
}

func (a *App) handleHealth(c *gin.Context) {
	ctx := c.Request.Context()
	body := map[string]any{
		"ok":           true,
		"service":      "laojitong-api",
		"rule_version": RuleVersion,
		"server_time":  FormatTime(a.now(), a.Loc),
		"pg":           "ok",
		"redis":        "ok",
	}
	if err := a.DB.Ping(ctx); err != nil {
		body["pg"] = "down"
		body["ok"] = false
	}
	if err := a.RDB.Ping(ctx).Err(); err != nil {
		body["redis"] = "down"
	}
	writeJSON(c, http.StatusOK, body)
}
