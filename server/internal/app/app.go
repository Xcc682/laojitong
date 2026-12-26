package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
)

const (
	RuleVersion     = "DEMO-1"
	RoleAdmin       = "admin"
	RoleHost        = "host"
	RoleAudit       = "audit"
	RoleStudent     = "student"
	TargetMinutes   = 480
	CreditHundredth = 50
)

// App 持有数据库、Redis 与配置，是所有 HTTP 处理器共享的依赖集合。
type App struct {
	exchangeWX func(context.Context, string, string, string) (string, error)
	Cfg        *Config
	DB         *pgxpool.Pool
	RDB        *redis.Client
	Loc        *time.Location
}

// User 是登录后的操作者。
type User struct {
	ID                     string
	Account                string
	Name                   string
	Role                   string
	CollegeID              string
	CollegeName            string
	ClassName              string
	IsDemo                 bool
	HasSelfie, WechatBound bool
	SessionClient          string
	SessionCreated         time.Time
}

// Term 是学期与绑定的规则版本。
type Term struct {
	ID               string
	Name             string
	StartDate        string // YYYY-MM-DD
	EndDate          string
	RuleVersion      string
	TargetMinutes    int
	CreditHundredths int
	IsDemo           bool
}

func (a *App) now() time.Time { return time.Now().In(a.Loc) }

func newID(prefix string) string {
	b := make([]byte, 4)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return prefix + "-" + strings.ToUpper(hex.EncodeToString(b))
}

func newToken() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

func newNumericCode() string {
	b := make([]byte, 4)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	n := (uint32(b[0])<<24 | uint32(b[1])<<16 | uint32(b[2])<<8 | uint32(b[3])) % 1000000
	return fmt.Sprintf("%06d", n)
}

// 已配置的校历优先。只有纯演示库可以自动衔接演示学期。
func (a *App) currentTerm(ctx context.Context, q DBTX) (*Term, error) {
	return a.termAt(ctx, q, a.now())
}
func (a *App) termAt(ctx context.Context, q DBTX, now time.Time) (*Term, error) {
	date := localDate(now, a.Loc)
	var id string
	err := q.QueryRow(ctx, `SELECT id FROM terms WHERE $1::date BETWEEN start_date AND end_date
 AND (NOT is_demo OR NOT EXISTS(SELECT 1 FROM terms WHERE NOT is_demo))
 ORDER BY start_date DESC,id LIMIT 1`, date).Scan(&id)
	if err == nil {
		return a.loadTerm(ctx, q, id)
	}
	if !isNoRows(err) {
		return nil, err
	}
	var demo bool
	if err = q.QueryRow(ctx, `SELECT count(*)>0 AND bool_and(is_demo) FROM terms`).Scan(&demo); err != nil {
		return nil, err
	}
	if !demo || !a.Cfg.AutoSeed {
		return nil, errConflict("TERM_UNAVAILABLE", "当前日期未配置学期，请联系管理员", nil)
	}
	id = termIDFor(now, a.Loc)
	y := now.In(a.Loc).Year()
	end := fmt.Sprintf("%d-07-31", y)
	name := fmt.Sprintf("%d-%d 学年第二学期", y-1, y)
	if now.In(a.Loc).Month() >= 8 {
		end = fmt.Sprintf("%d-12-31", y)
		name = fmt.Sprintf("%d-%d 学年第一学期", y, y+1)
	}
	// 使用单独的连接，兼容报表的只读快照。并发首次访问只初始化一次。
	_, err = a.DB.Exec(ctx, `INSERT INTO terms(id,name,start_date,end_date,rule_version,target_minutes,credit_hundredths,is_demo)
 VALUES($1,$2,$3,$4,$5,$6,$7,true) ON CONFLICT(id) DO UPDATE SET end_date=excluded.end_date
 WHERE terms.is_demo AND terms.end_date < excluded.start_date`, id, name, date, end, RuleVersion, TargetMinutes, CreditHundredth)
	if err != nil {
		return nil, err
	}
	t, err := a.loadTerm(ctx, a.DB, id)
	if err == nil && (t.StartDate > date || date > t.EndDate) {
		return nil, errConflict("TERM_UNAVAILABLE", "请核对学期起止日期", nil)
	}
	return t, err
}
func archivedTerm() *APIError {
	return errConflict("TERM_ARCHIVED", "往期学期已归档，仅供查看", nil)
}

func (a *App) loadTerm(ctx context.Context, q DBTX, id string) (*Term, error) {
	var t Term
	var sd, ed time.Time
	err := q.QueryRow(ctx, `SELECT id,name,start_date,end_date,rule_version,target_minutes,credit_hundredths,is_demo FROM terms WHERE id=$1`, id).
		Scan(&t.ID, &t.Name, &sd, &ed, &t.RuleVersion, &t.TargetMinutes, &t.CreditHundredths, &t.IsDemo)
	if err != nil {
		return nil, err
	}
	t.StartDate = sd.Format("2006-01-02")
	t.EndDate = ed.Format("2006-01-02")
	return &t, nil
}

// listTerms 返回系统内全部学期（按开始日期倒序），供前端切换查看往期记录。
func (a *App) listTerms(ctx context.Context, q DBTX, currentID string) ([]map[string]any, error) {
	rows, err := q.Query(ctx, `SELECT id,name,start_date,end_date,rule_version,target_minutes,credit_hundredths,is_demo FROM terms ORDER BY start_date DESC, id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]map[string]any, 0, 4)
	for rows.Next() {
		var t Term
		var sd, ed time.Time
		if err := rows.Scan(&t.ID, &t.Name, &sd, &ed, &t.RuleVersion, &t.TargetMinutes, &t.CreditHundredths, &t.IsDemo); err != nil {
			return nil, err
		}
		t.StartDate = sd.Format("2006-01-02")
		t.EndDate = ed.Format("2006-01-02")
		m := termJSON(&t)
		m["is_current"] = t.ID == currentID
		out = append(out, m)
	}
	return out, rows.Err()
}

// termIDFor 按“8 月起为第一学期”的约定推导学期编号。
// 年第一学期 y-(y+1)-1；第二学期 (y-1)-y-2。
func termIDFor(t time.Time, loc *time.Location) string {
	lt := t.In(loc)
	y := lt.Year()
	if lt.Month() >= 8 {
		return fmt.Sprintf("%d-%d-1", y, y+1)
	}
	return fmt.Sprintf("%d-%d-2", y-1, y)
}

func prevTermIDFor(t time.Time, loc *time.Location) string {
	lt := t.In(loc)
	y := lt.Year()
	if lt.Month() >= 8 {
		return fmt.Sprintf("%d-%d-2", y-1, y)
	}
	return fmt.Sprintf("%d-%d-1", y-1, y)
}

func writeAudit(ctx context.Context, q DBTX, at time.Time, actorID, actorName, action, objType, objID string, detail map[string]any, requestID string) error {
	if detail == nil {
		detail = map[string]any{}
	}
	b, err := json.Marshal(detail)
	if err != nil {
		return err
	}
	_, err = q.Exec(ctx, `INSERT INTO audit_logs(at,actor_id,actor_name,action,object_type,object_id,detail,request_id) VALUES($1,$2,$3,$4,$5,$6,$7::jsonb,$8)`,
		at, actorID, actorName, action, objType, objID, string(b), requestID)
	return err
}

func addHistory(ctx context.Context, q DBTX, recordID string, at time.Time, actor, action, note string) error {
	_, err := q.Exec(ctx, `INSERT INTO record_history(record_id,at,actor,action,note) VALUES($1,$2,$3,$4,$5)`, recordID, at, actor, action, note)
	return err
}

func isNoRows(err error) bool { return err == pgx.ErrNoRows }

func jsonStringArray(raw []byte) []string {
	out := []string{}
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &out)
	}
	if out == nil {
		out = []string{}
	}
	return out
}

func mustJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return "{}"
	}
	return string(b)
}

// Migrate 建表（幂等）。
func Migrate(ctx context.Context, db DBTX) error { return ensureSchema(ctx, db) }

// TermIDNow 返回当前演示学期编号。
func TermIDNow(a *App) string { return termIDFor(a.now(), a.Loc) }

// Sweep 定时兜底：把超过签退窗口的场次自动结场。
func (a *App) Sweep(ctx context.Context) error {
	tx, err := a.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err := a.finalizeDue(ctx, tx, a.now()); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
