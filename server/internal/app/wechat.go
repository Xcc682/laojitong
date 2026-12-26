package app

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

// 不接受客户端提供的 OpenID，不持久化 code、session_key 或原始 OpenID。
func (a *App) wechatIdentity(w *writeCtx) (string, error) {
	var in struct {
		Code string `json:"code"`
	}
	if err := w.bind(&in); err != nil {
		return "", err
	}
	if len(in.Code) < 4 || len(in.Code) > 256 {
		return "", errValidation("code", "微信登录已失效，请重试")
	}
	if a.Cfg.WXSecret == "" || a.Cfg.WXAppID == "" {
		return "", errConflict("WX_DISABLED", "微信登录暂不可用", nil)
	}
	n, err := countPunchChallenges.Run(w.ctx(), a.RDB, []string{a.Cfg.RedisPrefix + "wx:limit:" + w.c.ClientIP()}).Int()
	if err != nil {
		return "", errCodeService()
	}
	if n > 180 {
		return "", errTooMany("操作频繁，请稍后重试", 60)
	}
	exchange := a.exchangeWX
	if exchange == nil {
		exchange = exchangeWechatCode
	}
	openID, err := exchange(w.ctx(), a.Cfg.WXAppID, a.Cfg.WXSecret, in.Code)
	if err != nil || openID == "" {
		return "", errConflict("WX_CODE_INVALID", "微信验证失败，请重试", nil)
	}
	return sha256hex(a.Cfg.WXAppID + "\n" + openID), nil
}

func exchangeWechatCode(ctx context.Context, appID, secret, code string) (string, error) {
	q := url.Values{"appid": {appID}, "secret": {secret}, "js_code": {code}, "grant_type": {"authorization_code"}}
	client := http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, err := http.NewRequestWithContext(ctx, "GET", "https://api.weixin.qq.com/sns/jscode2session?"+q.Encode(), nil)
	if err != nil {
		return "", errors.New("wechat request failed")
	}
	res, err := client.Do(req)
	if err != nil {
		return "", errors.New("wechat unavailable")
	}
	defer res.Body.Close()
	var data struct {
		OpenID string `json:"openid"`
		Code   int    `json:"errcode"`
	}
	if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 8192)).Decode(&data) != nil || data.Code != 0 || data.OpenID == "" {
		return "", errors.New("wechat code rejected")
	}
	return data.OpenID, nil
}

func (a *App) wechatSession(w *writeCtx) (any, error) {
	identity, err := a.wechatIdentity(w)
	if err != nil {
		return nil, err
	}
	var uid string
	err = w.tx.QueryRow(w.ctx(), `SELECT p.user_id FROM student_profiles p JOIN enabled_users u ON u.id=p.user_id
 WHERE p.wechat_id_hash=$1 AND u.role='student' AND NOT u.is_demo`, identity).Scan(&uid)
	if isNoRows(err) {
		return nil, errUnauth("WX_NOT_BOUND", "请先用学号登录并绑定微信")
	}
	if err != nil {
		return nil, err
	}
	user, err := loadUserByID(w.ctx(), w.tx, uid)
	if err != nil {
		return nil, err
	}
	return a.issueSession(w, user, "wx_verified")
}

func (a *App) bindWechat(w *writeCtx) (any, error) {
	u := w.user
	if u.Role != RoleStudent || u.IsDemo {
		return nil, errForbidden("请使用个人学生账号")
	}
	if !u.HasSelfie {
		return nil, errConflict("SELFIE_REQUIRED", "请先拍摄头像", nil)
	}
	if w.now.Sub(u.SessionCreated) > 15*time.Minute {
		return nil, errConflict("LOGIN_REQUIRED", "请重新登录后绑定微信", nil)
	}
	identity, err := a.wechatIdentity(w)
	if err != nil {
		return nil, err
	}
	tag, err := w.tx.Exec(w.ctx(), `UPDATE student_profiles SET wechat_id_hash=$1,updated_at=$2
 WHERE user_id=$3 AND (wechat_id_hash IS NULL OR wechat_id_hash=$1)`, identity, w.now, u.ID)
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23505" {
		return nil, errConflict("WX_TAKEN", "当前微信已绑定其他学号", nil)
	}
	if err != nil {
		return nil, err
	}
	if tag.RowsAffected() != 1 {
		return nil, errConflict("WX_MISMATCH", "请使用该学号已绑定的微信", nil)
	}
	if _, err = w.tx.Exec(w.ctx(), `UPDATE sessions SET student_client='wx_verified' WHERE token=$1 AND user_id=$2`, bearerToken(w.c), u.ID); err != nil {
		return nil, err
	}
	if !u.WechatBound {
		w.audit("wechat_bind", "user", u.ID, nil)
	}
	return map[string]any{"ok": true}, nil
}
