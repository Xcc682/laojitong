package app

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"
)

func userJSON(u *User, term *Term) map[string]any {
	m := map[string]any{
		"id":           u.ID,
		"name":         u.Name,
		"role":         u.Role,
		"class_name":   classLabel(u.ClassName),
		"account":      u.Account,
		"college_id":   u.CollegeID,
		"college_name": u.CollegeName,
	}
	if u.schoolAdmin() {
		m["school_admin"] = true
	}
	if u.Role == RoleStudent && !u.IsDemo {
		m["personal_account"] = true
		m["has_selfie"] = u.HasSelfie
		m["wechat_bound"] = u.WechatBound
		m["wechat_verified"] = u.SessionClient == "wx_verified"
	}
	if term != nil {
		m["term_id"] = term.ID
		m["rule_version"] = term.RuleVersion
		m["target_minutes"] = term.TargetMinutes
		m["credit_hundredths"] = term.CreditHundredths
		m["is_demo"] = term.IsDemo
	}
	return m
}

// handleSession 登录：POST /sessions {account,password} → {token,user}。
func (a *App) handleSession(w *writeCtx) (any, error) {
	var in struct {
		Account  string `json:"account"`
		Password string `json:"password"`
	}
	if err := w.bind(&in); err != nil {
		return nil, err
	}
	in.Account = strings.TrimSpace(in.Account)
	if in.Account == "" {
		return nil, errValidation("account", "请输入账号")
	}
	if in.Password == "" {
		return nil, errValidation("password", "请输入密码")
	}
	var uid, hash string
	err := w.tx.QueryRow(w.ctx(), `SELECT id,password_hash FROM enabled_users WHERE account=$1 OR (student_no<>'' AND student_no=$1)`, in.Account).Scan(&uid, &hash)
	if err != nil && !isNoRows(err) {
		return nil, err
	}
	if isNoRows(err) || bcrypt.CompareHashAndPassword([]byte(hash), []byte(in.Password)) != nil {
		return nil, errUnauth("BAD_CREDENTIALS", "账号或密码错误")
	}
	u, err := loadUserByID(w.ctx(), w.tx, uid)
	if err != nil {
		return nil, err
	}
	return a.issueSession(w, u, studentClient(w))
}

func studentClient(w *writeCtx) string {
	switch w.c.GetHeader("X-Student-Client") {
	case "mini", "h5":
		return w.c.GetHeader("X-Student-Client")
	}
	return ""
}
func (a *App) issueSession(w *writeCtx, u *User, client string) (any, error) {
	u.SessionClient = client
	term, err := w.App.currentTerm(w.ctx(), w.tx)
	if err != nil {
		return nil, err
	}
	token := newToken()
	if _, err := w.tx.Exec(w.ctx(), `INSERT INTO sessions(token,user_id,created_at,expires_at,student_client) VALUES($1,$2,$3,$4,$5)`,
		token, u.ID, w.now, w.now.Add(a.Cfg.SessionTTL), client); err != nil {
		return nil, err
	}
	_ = writeAudit(w.ctx(), w.tx, w.now, u.ID, u.Name, "login", "user", u.ID, nil, w.requestID)
	return map[string]any{
		"ok":          true,
		"token":       token,
		"user":        userJSON(u, term),
		"term":        termJSON(term),
		"rule":        ruleJSON(term),
		"server_time": FormatTime(w.now, w.Loc),
	}, nil
}

func loadUserByID(ctx context.Context, q DBTX, id string) (*User, error) {
	var u User
	err := q.QueryRow(ctx, `SELECT u.id,u.account,u.name,u.role,u.college_id,COALESCE(c.name,''),COALESCE(col.name,''),u.is_demo,p.user_id IS NOT NULL,p.wechat_id_hash IS NOT NULL
		FROM users u LEFT JOIN student_profiles p ON p.user_id=u.id LEFT JOIN classes c ON c.id=u.class_id LEFT JOIN colleges col ON col.id=u.college_id WHERE u.id=$1`, id).
		Scan(&u.ID, &u.Account, &u.Name, &u.Role, &u.CollegeID, &u.ClassName, &u.CollegeName, &u.IsDemo, &u.HasSelfie, &u.WechatBound)
	if isNoRows(err) {
		return nil, errNotFound("用户不存在")
	}
	if err != nil {
		return nil, err
	}
	return &u, nil
}

func termJSON(t *Term) map[string]any {
	if t == nil {
		return nil
	}
	return map[string]any{
		"id":                t.ID,
		"name":              t.Name,
		"start_date":        t.StartDate,
		"end_date":          t.EndDate,
		"rule_version":      t.RuleVersion,
		"target_minutes":    t.TargetMinutes,
		"credit_hundredths": t.CreditHundredths,
		"is_demo":           t.IsDemo,
	}
}

func ruleJSON(t *Term) map[string]any {
	if t == nil {
		return nil
	}
	return map[string]any{
		"rule_version":      t.RuleVersion,
		"target_minutes":    t.TargetMinutes,
		"credit_hundredths": t.CreditHundredths,
		"is_demo":           t.IsDemo,
		"note":              fmt.Sprintf("%s · 学期累计有效 %d 分钟可认定 %.2f 学分", t.RuleVersion, t.TargetMinutes, float64(t.CreditHundredths)/100),
	}
}

// handleMe 返回当前登录用户与规则概要。
func (a *App) handleMe(c *gin.Context) {
	rid := requestIDOf(c)
	u := currentUser(c)
	ctx := c.Request.Context()
	term, err := a.currentTerm(ctx, a.DB)
	if err != nil {
		writeError(c, rid, err)
		return
	}
	writeJSON(c, http.StatusOK, map[string]any{
		"user":        userJSON(u, term),
		"term":        termJSON(term),
		"rule":        ruleJSON(term),
		"server_time": FormatTime(a.now(), a.Loc),
	})
}
