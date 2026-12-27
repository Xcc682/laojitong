package app

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/redis/go-redis/v9"
)

type roundState struct {
	RoundID   string    `json:"round_id"`
	Code      string    `json:"code"`
	Mode      string    `json:"mode,omitempty"`
	QRToken   string    `json:"qr_token,omitempty"`
	ExpiresAt time.Time `json:"expires_at"`
}

// 二维码载荷协议：ljt|qr|2|<activityId>|<in|out>|<roundId>|<token>
// token 为服务端生成的高熵随机串，与 6 位现场码完全分离；仅当前有效轮次可验。
const qrPayloadPrefix = "ljt|qr|2"

type qrPayload struct {
	ActivityID string
	Kind       string
	RoundID    string
	Token      string
}

func newQRToken() string {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

func buildQRPayload(activityID, kind, roundID, token string) string {
	return strings.Join([]string{"ljt", "qr", "2", activityID, kind, roundID, token}, "|")
}

func parseQRPayload(raw string) (qrPayload, bool) {
	var p qrPayload
	raw = strings.TrimSpace(raw)
	if len(raw) == 0 || len(raw) > 256 {
		return p, false
	}
	parts := strings.Split(raw, "|")
	if len(parts) != 7 || parts[0] != "ljt" || parts[1] != "qr" || parts[2] != "2" {
		return p, false
	}
	p = qrPayload{ActivityID: parts[3], Kind: parts[4], RoundID: parts[5], Token: parts[6]}
	if p.ActivityID == "" || len(p.ActivityID) > 64 || (p.Kind != "in" && p.Kind != "out") ||
		p.RoundID == "" || len(p.RoundID) > 64 || len(p.Token) < 16 || len(p.Token) > 128 {
		return qrPayload{}, false
	}
	return p, true
}

// roundTTL 返回当前核验方式下的凭证轮换周期：动态二维码默认 15 秒，6 位现场码默认 60 秒。
func (a *App) roundTTL(mode string) time.Duration {
	if mode == "qr" {
		if a != nil && a.Cfg != nil && a.Cfg.QRCodeTTL >= time.Second {
			return a.Cfg.QRCodeTTL
		}
		return 15 * time.Second
	}
	if a != nil && a.Cfg != nil && a.Cfg.CodeTTL >= time.Second {
		return a.Cfg.CodeTTL
	}
	return 60 * time.Second
}

func (a *App) roundKey(activityID, kind string) string {
	return a.Cfg.RedisPrefix + "round:" + activityID + ":" + kind
}

func (a *App) failKey(activityID, studentID string) string {
	return a.Cfg.RedisPrefix + "fail:" + activityID + ":" + studentID
}

func (a *App) lockKey(activityID, studentID string) string {
	return a.Cfg.RedisPrefix + "lock:" + activityID + ":" + studentID
}

func (a *App) geoFailKey(activityID, studentID string) string {
	return a.Cfg.RedisPrefix + "geofail:" + activityID + ":" + studentID
}

func (a *App) geoLockKey(activityID, studentID string) string {
	return a.Cfg.RedisPrefix + "geolock:" + activityID + ":" + studentID
}

// registerGeoFailure 记录一次定位/设备校验拦截；连续达到上限后暂停 60 秒，避免暴力试探围栏边界。
func (a *App) registerGeoFailure(ctx context.Context, activityID, studentID string) {
	if a.RDB == nil {
		return
	}
	key := a.geoFailKey(activityID, studentID)
	n, err := a.RDB.Incr(ctx, key).Result()
	if err != nil {
		return
	}
	if n == 1 {
		_ = a.RDB.Expire(ctx, key, GeoFailWindow).Err()
	}
	if int(n) >= GeoMaxFailures {
		_ = a.RDB.Set(ctx, a.geoLockKey(activityID, studentID), "1", time.Duration(GeoFailLockSeconds)*time.Second).Err()
		_ = a.RDB.Del(ctx, key).Err()
	}
}

// ensureRound 返回当前有效轮次；同一轮次内重复调用返回同一凭证与失效时间。
// 新轮次会作废旧轮次（数据库 + Redis），过期后重新生成。
// method=qr 时只生成高熵二维码令牌；method=code 时只使用 6 位现场码，互不混用。
func (a *App) ensureRound(ctx context.Context, tx pgx.Tx, act *ActivityRow, kind string, now time.Time) (*roundState, bool, *APIError) {
	if a.RDB == nil {
		return nil, false, errCodeService()
	}
	mode := attendanceModeOf(act.AttendanceMode)
	key := a.roundKey(act.ID, kind)
	raw, err := a.RDB.Get(ctx, key).Result()
	if err != nil && !errors.Is(err, redis.Nil) {
		return nil, false, errCodeService()
	}
	if err == nil {
		var cur roundState
		if json.Unmarshal([]byte(raw), &cur) == nil && cur.RoundID != "" && cur.Mode == mode && (mode != "qr" || cur.QRToken != "") {
			var dbCode, dbMethod, dbToken string
			var dbExp pgtype.Timestamptz
			var inv pgtype.Timestamptz
			derr := tx.QueryRow(ctx, `SELECT code, method, qr_token, expires_at, invalidated_at FROM code_rounds WHERE id=$1`, cur.RoundID).Scan(&dbCode, &dbMethod, &dbToken, &dbExp, &inv)
			if derr == nil && dbCode == cur.Code && dbMethod == mode && dbToken == cur.QRToken && !inv.Valid && dbExp.Valid && dbExp.Time.After(now) && now.Before(cur.ExpiresAt) {
				return &cur, true, nil
			}
			if derr != nil && !isNoRows(derr) {
				return nil, false, &APIError{Status: 500, Code: "INTERNAL_ERROR", Message: "读取轮次失败"}
			}
		}
	}
	// 生成新轮次
	if _, err := tx.Exec(ctx, `UPDATE code_rounds SET invalidated_at=$3 WHERE activity_id=$1 AND kind=$2 AND invalidated_at IS NULL`, act.ID, kind, now); err != nil {
		return nil, false, &APIError{Status: 500, Code: "INTERNAL_ERROR", Message: "更新轮次失败"}
	}
	token := ""
	if mode == "qr" {
		token = newQRToken()
	}
	ttl := a.roundTTL(mode)
	rnd := &roundState{RoundID: newID("RD"), Code: newNumericCode(), Mode: mode, QRToken: token, ExpiresAt: now.Add(ttl)}
	exp := rnd.ExpiresAt
	if _, err := tx.Exec(ctx, `INSERT INTO code_rounds(id,activity_id,kind,code,method,qr_token,created_at,expires_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8)`,
		rnd.RoundID, act.ID, kind, rnd.Code, rnd.Mode, rnd.QRToken, now, exp); err != nil {
		return nil, false, &APIError{Status: 500, Code: "INTERNAL_ERROR", Message: "写入轮次失败"}
	}
	b, _ := json.Marshal(rnd)
	if err := a.RDB.Set(ctx, key, b, ttl).Err(); err != nil {
		return nil, false, errCodeService()
	}
	return rnd, false, nil
}

// createRound：POST /activities/:id/rounds {} → {code, expires_at}
func (a *App) createRound(w *writeCtx) (any, error) {
	if !w.user.canPublish() && w.user.Role != RoleStudent {
		return nil, errForbidden("仅管理员或本场带队人可生成现场动态码")
	}
	id := w.c.Param("id")
	var in struct{}
	if err := w.bindOptional(&in); err != nil {
		return nil, err
	}
	var _ struct{}
	if err := a.finalizeDue(w.ctx(), w.tx, w.now); err != nil {
		return nil, err
	}
	if _, err := w.tx.Exec(w.ctx(), `SELECT id FROM activities WHERE id=$1 FOR UPDATE`, id); err != nil {
		return nil, err
	}
	act, err := loadActivity(w.ctx(), w.tx, id)
	if err != nil {
		return nil, err
	}
	if w.user.Role == RoleStudent && !act.canRunField(w.user) {
		return nil, errForbidden("你未获本场带队授权")
	}
	if !act.canRunField(w.user) {
		return nil, errNotFound("活动不存在或无权操作")
	}
	term, err := w.currentTerm()
	if err != nil {
		return nil, err
	}
	if act.TermID != term.ID {
		return nil, archivedTerm()
	}
	var kind string
	switch act.Status {
	case "in":
		kind = "in"
		if act.StartAt != nil && w.now.Before(*act.StartAt) {
			return nil, errConflict("PHASE_CHANGED", "活动尚未开始，暂不能生成签到码", map[string]any{"status": act.Status})
		}
		if act.EndAt != nil && w.now.After(*act.EndAt) {
			return nil, errConflict("PHASE_CHANGED", "已超过活动结束时间，不能生成签到码", map[string]any{"status": act.Status})
		}
	case "out":
		kind = "out"
	default:
		return nil, errConflict("PHASE_CHANGED", "当前阶段不能生成动态码：活动未开始、已结束或不在签到/签退阶段", map[string]any{"status": act.Status})
	}
	rnd, reused, aerr := a.ensureRound(w.ctx(), w.tx, act, kind, w.now)
	if aerr != nil {
		return nil, aerr
	}
	_ = writeAudit(w.ctx(), w.tx, w.now, w.user.ID, w.user.Name, "round_issue", "activity", act.ID, map[string]any{"kind": kind, "round_id": rnd.RoundID, "reused": reused}, w.requestID)
	remaining := int(rnd.ExpiresAt.Sub(w.now).Seconds())
	if remaining < 0 {
		remaining = 0
	}
	resp := map[string]any{
		"ok":                true,
		"activity_id":       act.ID,
		"kind":              kind,
		"method":            rnd.Mode,
		"expires_at":        FormatTime(rnd.ExpiresAt, a.Loc),
		"round_id":          rnd.RoundID,
		"reused":            reused,
		"ttl_seconds":       a.roundTTL(rnd.Mode).Seconds(),
		"remaining_seconds": remaining,
		"server_time":       FormatTime(w.now, a.Loc),
	}
	if rnd.Mode == "qr" {
		// 二维码模式只返回待编码载荷，不下发 6 位现场码。
		resp["qr_payload"] = buildQRPayload(act.ID, kind, rnd.RoundID, rnd.QRToken)
	} else {
		// 现场码模式只返回 6 位现场码，不生成二维码载荷。
		resp["code"] = rnd.Code
	}
	return resp, nil
}

type attendanceInput struct {
	Kind     string   `json:"kind"`
	Code     string   `json:"code"`
	Method   string   `json:"method"`
	Lat      *float64 `json:"lat"`
	Lng      *float64 `json:"lng"`
	Accuracy *float64 `json:"accuracy"`
}

// logGeoRejection 追加一条被拦截的定位/设备校验尝试。
// 注意：调用时所在的主事务会因返回错误而回滚，因此这里用独立连接写入，且 geo_rejections 不设外键，避免与主事务的行锁互相等待。
func (a *App) logGeoRejection(ctx context.Context, activityID, studentID, recordID, kind string, at time.Time, result string, distanceM, accuracyM *float64, radiusM int, fenceID, fenceName, deviceKey, requestID string) {
	if a.DB == nil {
		return
	}
	// 写日志使用不随请求取消的短超时上下文，避免客户端断开导致拦截证据丢失；device_id 列存摘要而非原文。
	// 失败请求不保存原始经纬度，仅记录所选围栏的半径/名称快照用于解释越界原因。
	lctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	if _, err := a.DB.Exec(lctx, `INSERT INTO geo_rejections(activity_id,student_id,record_id,kind,at,result,distance_m,accuracy_m,radius_m,fence_id,fence_name,device_id,request_id)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)`,
		activityID, studentID, recordID, kind, at, result, distanceM, accuracyM, radiusM, fenceID, fenceName, deviceKey, requestID); err != nil {
		log.Printf("geo rejection log failed: %v", err)
	}
}

func isDigits6(s string) bool {
	if len(s) != 6 {
		return false
	}
	for i := 0; i < 6; i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// attendance：POST /activities/:id/attendance {kind,code,method,lat,lng,accuracy}（请求头 X-Device-Id）
// 防作弊校验顺序：阶段/时间窗 → 错码锁定 → 动态码 → 报名与顺序 → 设备标识 → 定位精度与围栏 → 同设备多账号 → 相邻定位瞬移。
func (a *App) attendance(w *writeCtx) (any, error) {
	if w.user.Role != RoleStudent {
		return nil, errForbidden("仅学生本人可签到或签退")
	}
	id := w.c.Param("id")
	var in attendanceInput
	if err := a.readPunch(w, &in); err != nil {
		return nil, err
	}
	return a.attendanceFor(w, id, in)
}

// attendanceSubmit：POST /attendance/submit {code,method,lat,lng,accuracy}
// 无需客户端提前选定活动：按二维码载荷或 6 位现场码直接匹配本人已报名的进行中场次，复用同一校验逻辑。
func (a *App) attendanceSubmit(w *writeCtx) (any, error) {
	if w.user.Role != RoleStudent {
		return nil, errForbidden("仅学生本人可签到或签退")
	}
	var in attendanceInput
	if err := a.readPunch(w, &in); err != nil {
		return nil, err
	}
	in.Code = strings.TrimSpace(in.Code)
	in.Method = strings.TrimSpace(in.Method)
	if in.Code == "" {
		return nil, errValidation("code", "请提供现场核验凭证（6 位现场码或现场二维码）")
	}
	if in.Method == "scan" || strings.HasPrefix(in.Code, qrPayloadPrefix+"|") {
		p, ok := parseQRPayload(in.Code)
		if !ok {
			return nil, errValidation("code", "未能识别该二维码，请扫描现场动态二维码")
		}
		in.Method = "scan"
		in.Kind = p.Kind
		return a.attendanceFor(w, p.ActivityID, in)
	}
	if !isDigits6(in.Code) {
		return nil, errValidation("code", "请输入 6 位数字签到码/签退码")
	}
	in.Method = "manual"
	ctx := w.ctx()
	if err := a.finalizeDue(ctx, w.tx, w.now); err != nil {
		return nil, err
	}
	rows, err := w.tx.Query(ctx, `SELECT a.id, a.status,
		NOT EXISTS (SELECT 1 FROM attendance_events ev WHERE ev.enrollment_id=e.id AND ev.kind=a.status) AS needs_punch
		FROM activities a
		JOIN enrollments e ON e.activity_id=a.id AND e.student_id=$1 AND e.state='active'
		WHERE (a.college_id=$2 OR a.college_id='ORG-PTU' OR $3) AND a.status IN ('in','out') AND COALESCE(a.attendance_mode,'code')='code'`,
		w.user.ID, w.user.CollegeID, !w.user.IsDemo)
	if err != nil {
		return nil, err
	}
	type cand struct {
		id, status string
		needsPunch bool
	}
	var cands []cand
	for rows.Next() {
		var c cand
		if err := rows.Scan(&c.id, &c.status, &c.needsPunch); err != nil {
			rows.Close()
			return nil, err
		}
		cands = append(cands, c)
	}
	rows.Close()
	if a.RDB == nil {
		return nil, errCodeService()
	}
	var pending []cand
	for _, c := range cands {
		if c.needsPunch {
			pending = append(pending, c)
		}
		raw, rerr := a.RDB.Get(ctx, a.roundKey(c.id, c.status)).Result()
		if rerr != nil {
			continue
		}
		var rnd roundState
		if json.Unmarshal([]byte(raw), &rnd) != nil || rnd.Mode == "qr" || rnd.Code == "" {
			continue
		}
		if w.now.After(rnd.ExpiresAt) {
			continue
		}
		if subtle.ConstantTimeCompare([]byte(rnd.Code), []byte(in.Code)) == 1 {
			in.Kind = c.status
			return a.attendanceFor(w, c.id, in)
		}
	}
	if len(pending) == 1 {
		in.Kind = pending[0].status
		return a.attendanceFor(w, pending[0].id, in)
	}
	return nil, errValidation("code", "未找到匹配的现场码，请确认已报名本场活动且签到码未过期")
}

func (a *App) attendanceFor(w *writeCtx, id string, in attendanceInput) (any, error) {
	in.Kind = strings.TrimSpace(in.Kind)
	in.Code = strings.TrimSpace(in.Code)
	in.Method = strings.TrimSpace(in.Method)
	if in.Kind != "in" && in.Kind != "out" {
		return nil, errValidation("kind", "kind 须为 in（签到）或 out（签退）")
	}
	if in.Method != "scan" && in.Method != "manual" {
		return nil, errValidation("method", "method 须为 scan（扫码）或 manual（手动输入短码）")
	}
	if in.Code == "" {
		return nil, errValidation("code", "请提供现场核验凭证（6 位现场码或现场二维码）")
	}
	ctx := w.ctx()
	if err := a.finalizeDue(ctx, w.tx, w.now); err != nil {
		return nil, err
	}
	if _, err := w.tx.Exec(ctx, `SELECT id FROM activities WHERE id=$1 FOR UPDATE`, id); err != nil {
		return nil, err
	}
	act, err := loadActivity(ctx, w.tx, id)
	if err != nil {
		return nil, err
	}
	if act == nil || (w.user.IsDemo && act.CollegeID != schoolOrg && act.CollegeID != w.user.CollegeID) || act.Status == "draft" {
		return nil, errNotFound("活动不存在或无权查看")
	}
	term, err := w.currentTerm()
	if err != nil {
		return nil, err
	}
	if act.TermID != term.ID {
		return nil, archivedTerm()
	}
	fences := activeFences(act)
	fallbackFence := firstFenceMeta(fences)
	now := w.now
	mode := attendanceModeOf(act.AttendanceMode)
	// 1) 阶段校验（以数据库状态为准）
	wantStatus := "in"
	if in.Kind == "out" {
		wantStatus = "out"
	}
	if act.Status != wantStatus {
		var msg string
		switch {
		case act.Status == "in" && in.Kind == "out":
			msg = "尚未切换为签退阶段，请先完成签到并等待带队人切换"
		case act.Status == "out" && in.Kind == "in":
			msg = "已切换为签退阶段，签到凭证已失效，请完成签退"
		case act.Status == "published":
			msg = "活动尚未开场，暂不能签到或签退"
		case act.Status == "closed" || act.Status == "cancelled":
			msg = "活动已结束并停码，不能签到或签退；如有漏签请通过核对申请处理"
		default:
			msg = "当前阶段不能" + kindLabel(in.Kind)
		}
		return nil, errConflict("PHASE_CHANGED", msg, map[string]any{"status": act.Status})
	}
	if in.Kind == "in" {
		if act.StartAt != nil && now.Before(*act.StartAt) {
			return nil, errConflict("PHASE_CHANGED", "活动尚未开始，暂不能签到", map[string]any{"status": act.Status})
		}
		if act.EndAt != nil && now.After(*act.EndAt) {
			return nil, errConflict("PHASE_CHANGED", "已超过活动结束时间，不能签到", map[string]any{"status": act.Status})
		}
	}
	if act.EndAt != nil && now.After(act.EndAt.Add(a.Cfg.CodeWindow)) {
		return nil, errConflict("PHASE_CHANGED", "已超过签退窗口，现场核验凭证已失效", nil)
	}
	if a.RDB == nil {
		return nil, errCodeService()
	}
	// 2) 核验方式必须匹配：6 位现场码与动态二维码互不通用
	if mode == "qr" && in.Method != "scan" {
		return nil, errConflict("METHOD_MISMATCH", "本场使用动态二维码核验，请扫描现场二维码完成"+kindLabel(in.Kind), map[string]any{"attendance_mode": "qr"})
	}
	if mode == "code" && in.Method != "manual" {
		return nil, errConflict("METHOD_MISMATCH", "本场使用 6 位现场码核验，请输入带队人展示的现场码", map[string]any{"attendance_mode": "code"})
	}
	// 3) 频率限制：同一学生同场连续失败达到上限后暂停 60 秒
	lockKey := a.lockKey(act.ID, w.user.ID)
	if ttl, err := a.RDB.TTL(ctx, lockKey).Result(); err == nil && ttl > 0 {
		sec := int(ttl.Seconds())
		if sec < 1 {
			sec = 1
		}
		if mode == "qr" {
			return nil, errTooMany(fmt.Sprintf("现场二维码连续校验未通过次数过多，请 %d 秒后重试", sec), sec)
		}
		return nil, errTooMany(fmt.Sprintf("连续输错现场码次数过多，请 %d 秒后重试", sec), sec)
	} else if err != nil && !errors.Is(err, redis.Nil) {
		return nil, errCodeService()
	}
	// 4) 校验当前轮次（Redis 当前轮次 + 数据库有效性双重核对，旧凭证不复活）
	expiredMsg := "现场码已过期，请输入最新 6 位现场码"
	if mode == "qr" {
		expiredMsg = "二维码已过期或已刷新，请扫描当前现场二维码"
	}
	key := a.roundKey(act.ID, in.Kind)
	raw, err := a.RDB.Get(ctx, key).Result()
	if err != nil {
		if errors.Is(err, redis.Nil) {
			return nil, errConflict("EXPIRED_CODE", expiredMsg, nil)
		}
		return nil, errCodeService()
	}
	var rnd roundState
	if json.Unmarshal([]byte(raw), &rnd) != nil || rnd.RoundID == "" {
		return nil, errConflict("EXPIRED_CODE", expiredMsg, nil)
	}
	var dbCode, dbMethod, dbQR string
	var dbExp, dbInv pgtype.Timestamptz
	err = w.tx.QueryRow(ctx, `SELECT code, method, qr_token, expires_at, invalidated_at FROM code_rounds WHERE id=$1 AND activity_id=$2 AND kind=$3`, rnd.RoundID, act.ID, in.Kind).Scan(&dbCode, &dbMethod, &dbQR, &dbExp, &dbInv)
	if err != nil && !isNoRows(err) {
		return nil, err
	}
	if isNoRows(err) || dbInv.Valid || !dbExp.Valid || !dbExp.Time.After(now) || !now.Before(rnd.ExpiresAt) ||
		dbCode != rnd.Code || dbMethod != mode || dbQR != rnd.QRToken || rnd.Mode != mode {
		return nil, errConflict("EXPIRED_CODE", expiredMsg, nil)
	}
	if mode == "qr" {
		p, ok := parseQRPayload(in.Code)
		if !ok || p.ActivityID != act.ID || p.Kind != in.Kind {
			return nil, a.registerCredentialFailure(ctx, act.ID, w.user.ID, mode)
		}
		if p.RoundID != rnd.RoundID {
			// 能对上历史轮次令牌的是截图/刷新前扫到的旧码：提示已刷新，不计入失败锁定。
			var oldToken string
			oerr := w.tx.QueryRow(ctx, `SELECT qr_token FROM code_rounds WHERE id=$1 AND activity_id=$2 AND kind=$3`, p.RoundID, act.ID, in.Kind).Scan(&oldToken)
			if oerr == nil && oldToken != "" && subtle.ConstantTimeCompare([]byte(p.Token), []byte(oldToken)) == 1 {
				return nil, errConflict("EXPIRED_CODE", expiredMsg, nil)
			}
			if oerr != nil && !isNoRows(oerr) {
				return nil, oerr
			}
			return nil, a.registerCredentialFailure(ctx, act.ID, w.user.ID, mode)
		}
		if rnd.QRToken == "" || subtle.ConstantTimeCompare([]byte(p.Token), []byte(rnd.QRToken)) != 1 {
			return nil, a.registerCredentialFailure(ctx, act.ID, w.user.ID, mode)
		}
	} else if !isDigits6(in.Code) || in.Code != rnd.Code {
		return nil, a.registerCredentialFailure(ctx, act.ID, w.user.ID, mode)
	}
	// 4) 报名与顺序校验
	var enrollID, recID string
	err = w.tx.QueryRow(ctx, `SELECT e.id, r.id FROM enrollments e JOIN records r ON r.enrollment_id=e.id
		WHERE e.activity_id=$1 AND e.student_id=$2 AND e.state='active'`, act.ID, w.user.ID).Scan(&enrollID, &recID)
	if isNoRows(err) {
		return nil, &APIError{Status: 403, Code: "NOT_ENROLLED", Message: "未报名本活动，不能签到或签退"}
	}
	if err != nil {
		return nil, err
	}
	failKey := a.failKey(act.ID, w.user.ID)
	// 重复同阶段：单人单阶段只能成功一次，返回原事件回执（使用事件当时的围栏快照，不跟随后续活动半径变化）。
	var evID string
	var evAt time.Time
	var evMethod, evGeo, evFenceID, evFenceName string
	var evDist, evAcc, evTol pgtype.Float8
	var evRadius pgtype.Int4
	err = w.tx.QueryRow(ctx, `SELECT id,server_at,input_method,COALESCE(geo_status,''),distance_m,accuracy_m,radius_m,COALESCE(fence_id,''),COALESCE(fence_name,''),tolerance_m FROM attendance_events WHERE enrollment_id=$1 AND kind=$2`, enrollID, in.Kind).
		Scan(&evID, &evAt, &evMethod, &evGeo, &evDist, &evAcc, &evRadius, &evFenceID, &evFenceName, &evTol)
	if err == nil {
		_ = a.RDB.Del(ctx, failKey).Err()
		resp := map[string]any{
			"ok":          true,
			"id":          evID,
			"event_id":    evID,
			"activity_id": act.ID,
			"kind":        in.Kind,
			"server_at":   FormatTime(evAt, a.Loc),
			"method":      evMethod,
			"already":     true,
		}
		if evGeo == "ok" && evDist.Valid {
			g := map[string]any{"status": "ok", "distance_m": round1(evDist.Float64), "radius_m": act.GeoRadiusM, "fence_id": evFenceID}
			if evAcc.Valid {
				g["accuracy_m"] = round1(evAcc.Float64)
			}
			if evRadius.Valid {
				g["radius_m"] = int(evRadius.Int32)
			}
			if evFenceName != "" {
				g["fence_name"] = evFenceName
			}
			if evTol.Valid {
				g["tolerance_m"] = round1(evTol.Float64)
				g["allowed_m"] = round1(float64(g["radius_m"].(int)) + evTol.Float64)
			}
			resp["geo"] = g
		}
		return resp, nil
	}
	if !isNoRows(err) {
		return nil, err
	}
	if in.Kind == "out" {
		var inID string
		err = w.tx.QueryRow(ctx, `SELECT id FROM attendance_events WHERE enrollment_id=$1 AND kind='in'`, enrollID).Scan(&inID)
		if isNoRows(err) {
			return nil, errConflict("OUT_WITHOUT_IN", "尚未签到，不能签退；如已到场但未签到，请向管理员申请核对", nil)
		}
		if err != nil {
			return nil, err
		}
	}
	// 5) 设备标识 + 定位围栏 + 防代签/瞬移（任一不通过：不写考勤事件，仅追加拦截记录）
	// 先看是否因连续拦截被暂时锁定（避免暴力试探围栏边界）
	if ttl, err := a.RDB.TTL(ctx, a.geoLockKey(act.ID, w.user.ID)).Result(); err == nil && ttl > 0 {
		sec := int(ttl.Seconds())
		if sec < 1 {
			sec = 1
		}
		return nil, errTooMany(fmt.Sprintf("定位/设备校验连续未通过次数过多，请 %d 秒后重试", sec), sec)
	} else if err != nil && !errors.Is(err, redis.Nil) {
		return nil, errCodeService()
	}
	deviceID := strings.TrimSpace(w.c.GetHeader("X-Device-Id"))
	devHash := ""
	if validDeviceID(deviceID) {
		devHash = deviceKeyOf(deviceID)
	}
	reject := func(status int, code, msg string, extra map[string]any, result string, dist, acc *float64, fence Fence) *APIError {
		a.logGeoRejection(ctx, act.ID, w.user.ID, recID, in.Kind, now, result, dist, acc, fence.RadiusM, fence.ID, fence.Name, devHash, w.requestID)
		a.registerGeoFailure(ctx, act.ID, w.user.ID)
		return &APIError{Status: status, Code: code, Message: msg, Extra: extra}
	}
	if deviceID == "" {
		return nil, reject(422, "DEVICE_REQUIRED", "缺少设备标识，请刷新页面或重新进入小程序后重试", map[string]any{"field": "X-Device-Id"}, "device_missing", nil, nil, fallbackFence)
	}
	if !validDeviceID(deviceID) {
		return nil, reject(422, "DEVICE_REQUIRED", "设备标识格式不正确，请刷新页面或重新进入小程序后重试", map[string]any{"field": "X-Device-Id"}, "device_missing", nil, nil, fallbackFence)
	}
	if len(fences) == 0 {
		// GEO_NOT_CONFIGURED 依据有效围栏数为 0。
		return nil, errConflict("GEO_NOT_CONFIGURED", "活动尚未配置定位围栏，请联系管理员处理后再试", nil)
	}
	if in.Lat == nil || in.Lng == nil || in.Accuracy == nil {
		return nil, reject(422, "GEO_REQUIRED", kindLabel(in.Kind)+"须验证现场位置：请允许获取位置信息后重试", map[string]any{"field": "lat"}, "missing_geo", nil, in.Accuracy, fallbackFence)
	}
	if !validLat(*in.Lat) || !validLng(*in.Lng) {
		acc := round1(*in.Accuracy)
		return nil, reject(422, "GEO_INVALID", "定位坐标无效，请重新定位后重试", map[string]any{"field": "lat"}, "invalid_geo", nil, &acc, fallbackFence)
	}
	eval := evaluateGeofences(*in.Lat, *in.Lng, *in.Accuracy, fences)
	if eval.Reason == "invalid" {
		acc := round1(*in.Accuracy)
		return nil, reject(422, "GEO_INVALID", "定位坐标无效，请重新定位后重试", map[string]any{"field": "lat"}, "invalid_geo", nil, &acc, fallbackFence)
	}
	distVal, accVal := round1(eval.DistanceM), round1(*in.Accuracy)
	if eval.Reason == "low_accuracy" {
		return nil, reject(422, "GEO_ACCURACY_LOW", geoLowAccuracyMessage(*in.Accuracy),
			map[string]any{"field": "accuracy", "accuracy_m": accVal, "min_accuracy_m": GeoMinAccuracyM, "max_accuracy_m": GeoMaxAccuracyM, "distance_m": distVal},
			"low_accuracy", &distVal, &accVal, eval.Fence)
	}
	if !eval.OK {
		extra := map[string]any{
			"field":       "lat",
			"distance_m":  distVal,
			"exceeded_m":  round1(eval.ExceededM),
			"fence_id":    eval.Fence.ID,
			"fence_name":  eval.Fence.Name,
			"radius_m":    eval.RadiusM,
			"tolerance_m": round1(eval.ToleranceM),
			"allowed_m":   round1(eval.AllowedM),
			"accuracy_m":  accVal,
		}
		return nil, reject(422, "GEO_OUT_OF_RANGE", geoOutOfRangeMessage(in.Kind, eval), extra, "out_of_range", &distVal, &accVal, eval.Fence)
	}
	hitFence := eval.Fence
	tolVal := round1(eval.ToleranceM)
	// 同一设备在同一活动内不得为多名学生签到/签退（防代签与设备农场）
	var otherStudent string
	err = w.tx.QueryRow(ctx, `SELECT student_id FROM attendance_events WHERE activity_id=$1 AND device_id=$2 AND device_id<>'' AND student_id<>$3 LIMIT 1`, act.ID, devHash, w.user.ID).Scan(&otherStudent)
	if err == nil {
		return nil, reject(409, "DEVICE_SHARED", "该设备已用于其他同学在本活动的考勤，请使用本人设备；如确为设备借用，请联系管理员核对",
			map[string]any{"code_hint": "DEVICE_SHARED"}, "device_shared", &distVal, &accVal, hitFence)
	}
	if !isNoRows(err) {
		return nil, err
	}
	// 相邻两次成功定位不得出现不可能的速度（防瞬移/虚拟定位跳点）
	var prevAt pgtype.Timestamptz
	var prevLat, prevLng float64
	err = w.tx.QueryRow(ctx, `SELECT server_at,lat,lng FROM attendance_events WHERE student_id=$1 AND geo_status='ok' AND lat IS NOT NULL AND lng IS NOT NULL AND server_at <= $2 ORDER BY server_at DESC, id DESC LIMIT 1`, w.user.ID, now).Scan(&prevAt, &prevLat, &prevLng)
	if err == nil && prevAt.Valid {
		if bad, jd, jsec, speed := geoJump(prevAt.Time, now, prevLat, prevLng, *in.Lat, *in.Lng); bad {
			msg := fmt.Sprintf("与上一条定位记录相距约 %.1f 公里、几乎同时出现，疑似位置跳变；请到达现场后联系管理员核对", jd/1000)
			if jsec >= 1 {
				msg = fmt.Sprintf("与上一条定位记录相距约 %.1f 公里、仅间隔 %.0f 秒（折合约 %.0f km/h），疑似位置跳变；请到达现场后联系管理员核对", jd/1000, jsec, speed)
			}
			return nil, reject(422, "GEO_TELEPORT", msg,
				map[string]any{"field": "lat", "jump_distance_m": round1(jd), "elapsed_seconds": round1(jsec), "speed_kmh": math.Round(speed), "max_speed_kmh": GeoMaxSpeedKmh},
				"geo_jump", &distVal, &accVal, hitFence)
		}
	}
	if err != nil && !isNoRows(err) {
		return nil, err
	}

	evID = newID("EV")
	evAt = now.Truncate(time.Second)
	reqID := w.requestID
	if w.key != "" {
		reqID = w.key
	}
	_, err = w.tx.Exec(ctx, `INSERT INTO attendance_events(id,enrollment_id,record_id,activity_id,student_id,kind,server_at,input_method,round_id,request_id,lat,lng,accuracy_m,distance_m,geo_status,device_id,fence_id,fence_name,radius_m,tolerance_m)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,'ok',$15,$16,$17,$18,$19)`,
		evID, enrollID, recID, act.ID, w.user.ID, in.Kind, evAt, in.Method, rnd.RoundID, reqID, *in.Lat, *in.Lng, *in.Accuracy, distVal, devHash, hitFence.ID, hitFence.Name, hitFence.RadiusM, eval.ToleranceM)
	if err != nil {
		return nil, err
	}
	_ = a.RDB.Del(ctx, a.geoFailKey(act.ID, w.user.ID)).Err()
	label := "签到"
	methodLabel := "6 位现场码"
	if in.Kind == "out" {
		label = "签退"
	}
	if in.Method == "scan" {
		methodLabel = "现场动态二维码"
	}
	note := fmt.Sprintf("现场%s（服务端时间）· 定位距%s中心 %d 米（围栏 %d 米，精度 ±%d 米）", methodLabel, hitFence.Name, int(math.Round(eval.DistanceM)), hitFence.RadiusM, int(math.Round(*in.Accuracy)))
	if err := addHistory(ctx, w.tx, recID, evAt, w.user.Name, label, note); err != nil {
		return nil, err
	}
	w.audit("attendance_"+in.Kind, "activity", act.ID, map[string]any{
		"event_id": evID, "method": in.Method, "record_id": recID,
		"distance_m": distVal, "accuracy_m": accVal,
		"fence_id": hitFence.ID, "fence_name": hitFence.Name, "radius_m": hitFence.RadiusM, "tolerance_m": tolVal,
		"device_key": devHash,
	})
	_ = a.RDB.Del(ctx, failKey).Err()
	return map[string]any{
		"ok":          true,
		"id":          evID,
		"event_id":    evID,
		"activity_id": act.ID,
		"kind":        in.Kind,
		"server_at":   FormatTime(evAt, a.Loc),
		"method":      in.Method,
		"already":     false,
		"geo": map[string]any{
			"status":      "ok",
			"distance_m":  distVal,
			"accuracy_m":  accVal,
			"radius_m":    hitFence.RadiusM,
			"tolerance_m": tolVal,
			"allowed_m":   round1(eval.AllowedM),
			"fence_id":    hitFence.ID,
			"fence_name":  hitFence.Name,
		},
	}, nil
}

func kindLabel(kind string) string {
	if kind == "in" {
		return "签到"
	}
	return "签退"
}

// registerCredentialFailure 记录一次错码或无效二维码；连续达到上限后暂停 60 秒。
func (a *App) registerCredentialFailure(ctx context.Context, activityID, studentID, mode string) *APIError {
	failKey := a.failKey(activityID, studentID)
	lockKey := a.lockKey(activityID, studentID)
	n, err := a.RDB.Incr(ctx, failKey).Result()
	if err != nil {
		return errCodeService()
	}
	if n == 1 {
		_ = a.RDB.Expire(ctx, failKey, 10*time.Minute).Err()
	}
	if int(n) >= a.Cfg.MaxCodeFailures {
		_ = a.RDB.Set(ctx, lockKey, "1", a.Cfg.CodeLockTTL).Err()
		_ = a.RDB.Del(ctx, failKey).Err()
		sec := int(a.Cfg.CodeLockTTL.Seconds())
		if mode == "qr" {
			return errTooMany(fmt.Sprintf("现场二维码连续无效 %d 次，已暂停 %d 秒，请稍后扫描最新现场二维码", n, sec), sec)
		}
		return errTooMany(fmt.Sprintf("现场码连续错误 %d 次，已暂停 %d 秒，请稍后输入最新现场码", n, sec), sec)
	}
	remaining := a.Cfg.MaxCodeFailures - int(n)
	if mode == "qr" {
		return errUnprocessable("QR_INVALID", fmt.Sprintf("二维码无效或与当前场次不符，请扫描最新现场二维码（还可尝试 %d 次）", remaining), map[string]any{"remaining": remaining})
	}
	return errUnprocessable("CODE_INVALID", fmt.Sprintf("现场码不正确，请核对后重试（还可尝试 %d 次）", remaining), map[string]any{"remaining": remaining})
}
