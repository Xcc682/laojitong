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
	Cfg *Config
	DB  *pgxpool.Pool
	RDB *redis.Client
	Loc *time.Location
}

// User 是登录后的操作者。
type User struct {
	ID          string
	Account     string
	Name        string
	Role        string
	CollegeID   string
	CollegeName string
	ClassName   string
	IsDemo      bool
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

// currentTerm 返回当前演示学期（按日期推导，与种子逻辑一致）。
func (a *App) currentTerm(ctx context.Context, q DBTX) (*Term, error) {
	id := termIDFor(a.now(), a.Loc)
	return a.loadTerm(ctx, q, id)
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
