package app

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"golang.org/x/crypto/bcrypt"
)

// SeedIfEmpty 在数据库为空时写入整套虚构演示数据。整个种子在单个事务中完成。
func (a *App) SeedIfEmpty(ctx context.Context) (bool, error) {
	var n int
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM users`).Scan(&n); err != nil {
		return false, err
	}
	if n > 0 {
		return false, nil
	}
	tx, err := a.DB.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(724001)`); err != nil {
		return false, err
	}
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM users`).Scan(&n); err != nil {
		return false, err
	}
	if n > 0 {
		return false, nil
	}
	ref := a.now().Truncate(time.Second)
	if a.Cfg.SeedNow != nil {
		ref = a.Cfg.SeedNow.In(a.Loc).Truncate(time.Second)
	}
	s := &seedData{ctx: ctx, tx: tx, loc: a.Loc, ref: ref, names: map[string]string{}}
	s.today = time.Date(ref.Year(), ref.Month(), ref.Day(), 0, 0, 0, 0, a.Loc)
	s.run()
	if s.err != nil {
		return false, fmt.Errorf("seed: %w", s.err)
	}
	if err := tx.Commit(ctx); err != nil {
		return false, err
	}
	return true, nil
}

type seedAct struct {
	id, termID, collegeID, ownerID              string
	title, campus, place, task, standard, notes string
	capacity                                    int
	startAt, endAt, deadline                    *time.Time
	status, reason                              string
	closedAt, openedAt, switchedOutAt           *time.Time
	createdAt, updatedAt                        time.Time
	geoLat, geoLng                              *float64
	geoRadiusM                                  int
	attendanceMode                              string
}

// 99 为演示院系码。按种子班级及固定 ID 分配，保留短账号，避免占用已注册学号。
const demoNumbersSQL = `
WITH numbers AS (
 SELECT id, CASE
 WHEN id IN ('U-STU1','U-STU2') THEN '20241990110'||right(id,1)
 WHEN id ~ '^U-S0[1-4]$' THEN '20241990110'||(right(id,1)::int+2)::text
 WHEN id IN ('U-S05','U-S06') THEN '20241990120'||(right(id,1)::int-4)::text
 WHEN id ~ '^U-C(0[1-9]|[12][0-9]|30)$' THEN '2025199021'||right(id,2)
 WHEN id ~ '^U-D0[1-5]$' THEN '2024199031'||right(id,2)
 END AS no FROM users WHERE role='student' AND is_demo AND student_no=''
)
UPDATE users u SET student_no=n.no FROM numbers n
WHERE u.id=n.id AND n.no IS NOT NULL AND NOT EXISTS
 (SELECT 1 FROM users x WHERE x.student_no=n.no OR x.account=n.no)
 AND NOT EXISTS (SELECT 1 FROM student_registry x WHERE x.student_no=n.no)`

// 高德“莆田学院紫霄校区”各区 POI 转为 WGS84。演示活动无独立场地定位时使用对应片区参考点。
var seedCampusGeo = map[string]geoPoint{
	"紫霄中区": {Lat: 25.509705, Lng: 119.052903, RadiusM: 150},
	"紫霄西区": {Lat: 25.507477, Lng: 119.040790, RadiusM: 150},
	"紫霄东区": {Lat: 25.512526, Lng: 119.057086, RadiusM: 150},
}

var seedVenueGeo = map[string]geoPoint{
	"A-101":   seedCampusGeo["紫霄西区"],
	"A-B01":   seedCampusGeo["紫霄西区"],
	"A-C01":   {Lat: 25.512526, Lng: 119.057086, RadiusM: 200},
	"A-103":   {Lat: 25.512381, Lng: 119.050475, RadiusM: 150}, // 紫霄校区图书馆
	"A-110":   {Lat: 25.512381, Lng: 119.050475, RadiusM: 150},
	"A-LIVE1": {Lat: 25.512381, Lng: 119.050475, RadiusM: 150},
}

var seedRadii = map[string]int{
	"A-102": 120, "A-104": 200, "A-105": 120, "A-106": 100, "A-107": 80,
	"A-108": 100, "A-109": 120, "A-H02": 120, "A-H05": 120,
}

func seedGeoFor(id, campus string) geoPoint {
	if g, ok := seedVenueGeo[id]; ok {
		return g
	}
	g, ok := seedCampusGeo[campus]
	if !ok {
		g = seedCampusGeo["紫霄中区"]
	}
	if r, ok := seedRadii[id]; ok {
		g.RadiusM = r
	}
	return g
}

type seedData struct {
	ctx   context.Context
	tx    pgx.Tx
	loc   *time.Location
	ref   time.Time
	today time.Time
	err   error
	names map[string]string

	curTermID  string
	prevTermID string
	hostID     string
	host2ID    string
	auditID    string
	auditName  string
	hostName   string
	host2Name  string
	mgmtID     string
	mechID     string
}

func (s *seedData) exec(sql string, args ...any) {
	if s.err != nil {
		return
	}
	if _, err := s.tx.Exec(s.ctx, sql, args...); err != nil {
		s.err = fmt.Errorf("%s => %w", strings.Join(strings.Fields(sql)[:minInt(6, len(strings.Fields(sql)))], " "), err)
	}
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func (s *seedData) day(offset int) time.Time { return s.today.AddDate(0, 0, offset) }

func (s *seedData) at(offset, h, m, sec int) time.Time {
	d := s.day(offset)
	return time.Date(d.Year(), d.Month(), d.Day(), h, m, sec, 0, s.loc)
}

func tp(t time.Time) *time.Time { return &t }

func (s *seedData) name(uid string) string { return s.names[uid] }

func (s *seedData) run() {
	y := s.today.Year()
	s.curTermID = termIDFor(s.today, s.loc)
	s.prevTermID = prevTermIDFor(s.today, s.loc)
	curStart := s.today.AddDate(0, 0, -30).Format("2006-01-02")
	curEnd := s.today.AddDate(0, 0, 60).Format("2006-01-02")
	curName := fmt.Sprintf("%d-%d 学年第一学期", y, y+1)
	if s.today.Month() < 8 {
		curName = fmt.Sprintf("%d-%d 学年第二学期", y-1, y)
	}
	prevName := fmt.Sprintf("%d-%d 学年第二学期（历史学期）", y-1, y)
	if s.today.Month() < 8 {
		prevName = fmt.Sprintf("%d-%d 学年第一学期（历史学期）", y-1, y)
	}
	// 学期
	s.exec(`INSERT INTO terms(id,name,start_date,end_date,rule_version,target_minutes,credit_hundredths,is_demo) VALUES($1,$2,$3::date,$4::date,$5,$6,$7,true)`,
		s.curTermID, curName, curStart, curEnd, RuleVersion, TargetMinutes, CreditHundredth)
	s.exec(`INSERT INTO terms(id,name,start_date,end_date,rule_version,target_minutes,credit_hundredths,is_demo) VALUES($1,$2,$3::date,$4::date,$5,$6,$7,true)`,
		s.prevTermID, prevName, s.today.AddDate(0, 0, -220).Format("2006-01-02"), s.today.AddDate(0, 0, -130).Format("2006-01-02"), "DEMO-0", TargetMinutes, CreditHundredth)

	// 学院与班级
	s.mgmtID, s.mechID = "COL-MGMT", "COL-MECH"
	s.exec(`INSERT INTO colleges(id,name) VALUES('COL-MGMT','管理学院'),('COL-MECH','机电学院'),('ORG-PTU','莆田学院')`)
	classes := []struct{ id, name, college string }{
		{"CLS-ACC1", "24会计1班", s.mgmtID},
		{"CLS-ACC2", "24会计2班", s.mgmtID},
		{"CLS-EC1", "25电商1班", s.mgmtID},
		{"CLS-BIZ0", "24工商1班", s.mgmtID},
		{"CLS-ME1", "24机电1班", s.mechID},
	}
	for i, c := range classes {
		s.exec(`INSERT INTO classes(id,name,college_id,sort) VALUES($1,$2,$3,$4)`, c.id, c.name, c.college, i+1)
	}

	// 账号（全部虚构，统一密码 demo123）
	hash, err := bcrypt.GenerateFromPassword([]byte("demo123"), bcrypt.MinCost)
	if err != nil {
		s.err = err
		return
	}
	pw := string(hash)
	type u struct{ id, account, name, role, college, class string }
	users := []u{
		{"U-ADMIN", "admin", "全校管理员", RoleAdmin, schoolOrg, ""},
		{"U-HOST", "host", "陈立行", RoleHost, s.mgmtID, ""},
		{"U-AUDIT", "audit", "周文清", RoleAudit, s.mgmtID, ""},
		{"U-HOST2", "host2", "郑海峰", RoleHost, s.mechID, ""},
		{"U-STU1", "stu1", "林晓满", RoleStudent, s.mgmtID, "CLS-ACC1"},
		{"U-STU2", "stu2", "苏明远", RoleStudent, s.mgmtID, "CLS-ACC1"},
		{"U-S01", "s01", "许嘉禾", RoleStudent, s.mgmtID, "CLS-ACC1"},
		{"U-S02", "s02", "何雨桐", RoleStudent, s.mgmtID, "CLS-ACC1"},
		{"U-S03", "s03", "郭子昂", RoleStudent, s.mgmtID, "CLS-ACC1"},
		{"U-S04", "s04", "蔡思琪", RoleStudent, s.mgmtID, "CLS-ACC1"},
		{"U-S05", "s05", "谢安然", RoleStudent, s.mgmtID, "CLS-ACC2"},
		{"U-S06", "s06", "罗一鸣", RoleStudent, s.mgmtID, "CLS-ACC2"},
	}
	cNames := []string{
		"王梓涵", "李欣怡", "张浩然", "刘诗雨", "陈俊杰", "杨梦瑶", "赵子轩", "黄婉清", "周铭泽", "吴佳宁",
		"徐嘉豪", "孙语嫣", "马天佑", "朱若曦", "胡明轩", "郭思彤", "林子豪", "何静怡", "高文博", "罗欣妍",
		"郑凯文", "梁雅琪", "谢景行", "宋可馨", "唐子墨", "许若溪", "韩宇航", "冯书瑶", "邓晨曦", "曹雨萌",
	}
	for i, nm := range cNames {
		acct := fmt.Sprintf("c%02d", i+1)
		users = append(users, u{fmt.Sprintf("U-C%02d", i+1), acct, nm, RoleStudent, s.mgmtID, "CLS-EC1"})
	}
	dNames := []string{"宋致远", "唐可欣", "冯俊驰", "邓诗涵", "曹明哲"}
	for i, nm := range dNames {
		acct := fmt.Sprintf("d%02d", i+1)
		users = append(users, u{fmt.Sprintf("U-D%02d", i+1), acct, nm, RoleStudent, s.mechID, "CLS-ME1"})
	}
	for _, x := range users {
		s.names[x.id] = x.name
		var classID any
		if x.class != "" {
			classID = x.class
		}
		s.exec(`INSERT INTO users(id,account,name,role,college_id,class_id,password_hash,is_demo) VALUES($1,$2,$3,$4,$5,$6,$7,true)`,
			x.id, x.account, x.name, x.role, x.college, classID, pw)
	}
	s.exec(demoNumbersSQL)
	s.hostID, s.host2ID, s.auditID = "U-HOST", "U-HOST2", "U-AUDIT"
	s.hostName, s.host2Name, s.auditName = s.names["U-HOST"], s.names["U-HOST2"], s.names["U-AUDIT"]

	s.seedFutureActivities()
	s.seedHistory()
	s.seedPrevTerm()
	s.seedRosterCredits()
	s.exec(`INSERT INTO meta(key,value) VALUES('schema_version','1') ON CONFLICT (key) DO UPDATE SET value=EXCLUDED.value`)
	s.exec(`INSERT INTO meta(key,value) VALUES('seeded_at',$1) ON CONFLICT (key) DO UPDATE SET value=EXCLUDED.value`, FormatTime(s.ref, s.loc))
}

func (s *seedData) act(a seedAct) *seedAct {
	created := a.createdAt
	if created.IsZero() {
		created = s.ref.Add(-48 * time.Hour)
	}
	updated := a.updatedAt
	if updated.IsZero() {
		updated = created
	}
	if a.geoLat == nil || a.geoLng == nil {
		g := seedGeoFor(a.id, a.campus)
		lat, lng := g.Lat, g.Lng
		a.geoLat, a.geoLng = &lat, &lng
		if a.geoRadiusM == 0 {
			a.geoRadiusM = g.RadiusM
		}
	}
	if a.geoRadiusM == 0 {
		a.geoRadiusM = DefaultGeoRadiusM
	}
	mode := attendanceModeOf(a.attendanceMode)
	s.exec(`INSERT INTO activities(id,term_id,college_id,owner_id,title,campus,place,task,standard,notes,capacity,start_at,end_at,deadline,status,reason,closed_at,opened_at,switched_out_at,created_at,updated_at,version,geo_lat,geo_lng,geo_radius_m,attendance_mode)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,1,$22,$23,$24,$25)`,
		a.id, a.termID, a.collegeID, a.ownerID, a.title, a.campus, a.place, a.task, a.standard, a.notes, a.capacity,
		a.startAt, a.endAt, a.deadline, a.status, a.reason, a.closedAt, a.openedAt, a.switchedOutAt, created, updated,
		a.geoLat, a.geoLng, a.geoRadiusM, mode)
	// 新库种子与存量迁移保持一致：每场单点活动恰有一处围栏（稳定 ID，名称取 place，空则“活动场地”）。
	s.exec(`INSERT INTO activity_fences(id,activity_id,name,lat,lng,radius_m,sort_order,created_at) VALUES($1,$2,$3,$4,$5,$6,0,$7) ON CONFLICT DO NOTHING`,
		legacyFenceID(a.id), a.id, placeOrFallback(a.place), *a.geoLat, *a.geoLng, a.geoRadiusM, created)
	return &a
}

func (s *seedData) hist(recID string, at time.Time, actor, action, note string) {
	s.exec(`INSERT INTO record_history(record_id,at,actor,action,note) VALUES($1,$2,$3,$4,$5)`, recID, at, actor, action, note)
}

func (s *seedData) enroll(act *seedAct, studentID string, enrolledAt time.Time) (string, string) {
	enrollID, recID := newID("E"), newID("R")
	s.exec(`INSERT INTO enrollments(id,activity_id,student_id,state,enrolled_at,version) VALUES($1,$2,$3,'active',$4,1)`, enrollID, act.id, studentID, enrolledAt)
	s.exec(`INSERT INTO records(id,enrollment_id,activity_id,student_id,term_id,status,completion,created_at,updated_at,version) VALUES($1,$2,$3,$4,$5,'active','pending',$6,$6,1)`,
		recID, enrollID, act.id, studentID, act.termID, enrolledAt)
	s.hist(recID, enrolledAt, s.name(studentID), "报名", "报名参加「"+act.title+"」")
	return enrollID, recID
}

func (s *seedData) event(enrollID, recID string, act *seedAct, studentID, kind string, at time.Time, method string) {
	evID := newID("EV")
	var lat, lng, accuracy, distance float64
	if act.geoLat != nil && act.geoLng != nil {
		lat, lng, accuracy, distance = seedGeoEvidence(*act.geoLat, *act.geoLng, studentID, kind)
	}
	s.exec(`INSERT INTO attendance_events(id,enrollment_id,record_id,activity_id,student_id,kind,server_at,input_method,round_id,request_id,lat,lng,accuracy_m,distance_m,geo_status,device_id)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,'ok',$15)`,
		evID, enrollID, recID, act.id, studentID, kind, at, method, "RD-SEED-"+kind, "seed", lat, lng, accuracy, distance, "seed-"+strings.ToLower(studentID))
	label := "签到"
	if kind == "out" {
		label = "签退"
	}
	note := "6 位现场码（演示数据）"
	if method == "scan" {
		note = "现场动态二维码（演示数据）"
	}
	s.hist(recID, at, s.name(studentID), label, note)
}

func (s *seedData) setDone(recID string, done bool, note string, at time.Time, noteForFail string) {
	if done {
		s.exec(`UPDATE records SET completion='done', completion_note=$2 WHERE id=$1`, recID, note)
		s.hist(recID, at, s.hostName, "带队确认完成", note)
	} else {
		s.exec(`UPDATE records SET completion='fail', completion_note=$2 WHERE id=$1`, recID, noteForFail)
		s.hist(recID, at, s.hostName, "带队标记未完成", noteForFail)
	}
}

// approveSeed 为历史记录写入一条已生效的通过决定。
func (s *seedData) approveSeed(recID string, act *seedAct, studentID string, start, end time.Time, minutes int, ruleVersion, decisionID string, at time.Time, actorID, actorName string) {
	s.exec(`INSERT INTO decisions(id,record_id,activity_id,student_id,term_id,revision,action,start_at,end_at,source,minutes,rule_version,reason,actor_id,actor_name,created_at)
		VALUES($1,$2,$3,$4,$5,1,'approve',$6,$7,'scan',$8,$9,'', $10,$11,$12)`,
		decisionID, recID, act.id, studentID, act.termID, start, end, minutes, ruleVersion, actorID, actorName, at)
	s.exec(`UPDATE records SET status='approved', minutes=$2, current_decision_id=$3, revision=1, reason='' WHERE id=$1`, recID, minutes, decisionID)
	s.hist(recID, at, actorName, "审核通过", fmt.Sprintf("计入 %d 分钟（规则 %s，决定 %s）", minutes, ruleVersion, decisionID))
}

func (s *seedData) closeRec(recID, status, anomaly, reason string, at time.Time) {
	s.exec(`UPDATE records SET status=$2, anomaly=$3, reason=$4, updated_at=$5 WHERE id=$1`, recID, status, anomaly, reason, at)
}

func (s *seedData) seedFutureActivities() {
	t := s.curTermID
	base := func(id, title, campus, place, task, standard, notes string, cap int, start, end time.Time) seedAct {
		return seedAct{id: id, termID: t, collegeID: s.mgmtID, ownerID: s.hostID, title: title, campus: campus, place: place,
			task: task, standard: standard, notes: notes, capacity: cap, startAt: tp(start), endAt: tp(end), deadline: tp(start),
			status: "published", createdAt: s.ref.Add(-24 * time.Hour), updatedAt: s.ref.Add(-24 * time.Hour)}
	}
	list := []seedAct{
		base("A-101", "渭庄社区清扫", "紫霄西区", "渭庄3-4号学生社区楼下集合",
			"清理社区公共区域垃圾与楼道杂物，按分区完成并交还清扫工具", "分区验收合格，工具全部归还",
			"提供扫帚、垃圾夹和手套；雨天改为楼道清洁；可申请轻体力岗位（垃圾分类宣传）。", 30, s.at(2, 14, 0, 0), s.at(2, 16, 0, 0)),
		base("A-102", "校园花圃养护", "紫霄中区", "中心花园东侧花圃",
			"清除花圃杂草、松土并清运落叶", "花圃无杂草，落叶清运完毕",
			"提供小铲与手套；雨天顺延；体力要求中等。", 20, s.at(3, 9, 0, 0), s.at(3, 11, 0, 0)),
		base("A-103", "图书馆书架整理", "紫霄中区", "李文正图书馆二楼阅览室",
			"按索书号整理归还图书并擦拭书架", "图书按序归位，抽检合格",
			"需保持安静；提供抹布；可申请轻体力岗位（标签核对）。", 25, s.at(4, 14, 30, 0), s.at(4, 16, 30, 0)),
		base("A-104", "操场清洁", "紫霄东区", "东区田径场入口集合",
			"清理看台与跑道周边垃圾并回收矿泉水瓶", "看台与跑道无散落垃圾",
			"提供垃圾袋与夹子；雨天取消或改期。", 40, s.at(5, 8, 30, 0), s.at(5, 10, 30, 0)),
		base("A-105", "食堂志愿服务", "紫霄西区", "渭庄餐厅一楼大厅",
			"就餐高峰期回收餐盘、擦拭餐桌并引导排队", "餐桌随走随清，餐盘回收有序",
			"提供围裙与口罩；可申请轻体力岗位（文明就餐引导）。", 15, s.at(6, 11, 0, 0), s.at(6, 13, 0, 0)),
		base("A-106", "自行车整理", "紫霄西区", "渭庄3号楼自行车棚",
			"将自行车按区域摆放整齐并清理车棚杂物", "车辆分区摆放整齐，通道无堆积",
			"提供手套；雨天改为车棚内部整理。", 20, s.at(7, 15, 0, 0), s.at(7, 17, 0, 0)),
		base("A-107", "校园文明引导", "紫霄中区", "教学楼A栋一层大厅",
			"在教学楼入口引导同学有序通行并提醒佩戴校徽", "高峰时段通行有序，无拥堵",
			"提供志愿者马甲；站立服务约2小时。", 1, s.at(2, 8, 0, 0), s.at(2, 10, 0, 0)),
		base("A-108", "档案室整理", "紫霄中区", "行政楼三层档案室",
			"按年份整理档案盒并录入柜位标签", "档案盒按序上架，标签清晰",
			"提供手套与标签纸；需保持安静。", 20, s.at(3, 14, 0, 0), s.at(3, 16, 0, 0)),
		base("A-109", "教学楼走廊清洁", "紫霄东区", "东区教学楼二层走廊",
			"清扫走廊并擦拭扶手", "走廊地面无杂物，扶手无积灰",
			"提供拖把与水桶；可与前一场次连续参加。", 20, s.at(3, 16, 0, 0), s.at(3, 17, 0, 0)),
		base("A-110", "校园秩序维护", "紫霄中区", "李文正图书馆南广场",
			"整理共享单车并引导车辆停放", "车辆停放整齐，通道畅通",
			"提供手套；与档案室整理时段部分重叠，请注意冲突。", 20, s.at(3, 15, 0, 0), s.at(3, 17, 0, 0)),
	}
	// 示例数据同时覆盖两种现场核验方式：动态二维码与 6 位现场码。
	for i := range list {
		if list[i].id == "A-103" || list[i].id == "A-106" || list[i].id == "A-109" {
			list[i].attendanceMode = "qr"
		}
	}
	for i := range list {
		a := s.act(list[i])
		leader := "U-C28"
		if a.id == "A-110" {
			leader = "U-C27"
		}
		s.exec(`INSERT INTO activity_leaders(activity_id,student_id) VALUES($1,$2)`, a.id, leader)
		if a.id == "A-107" {
			s.enroll(a, "U-S01", s.ref.Add(-20*time.Hour))
		}
		if a.id == "A-108" {
			s.enroll(a, "U-C01", s.ref.Add(-20*time.Hour))
		}
	}

	// 已撤销活动（保留原名单中的撤销状态，释放名额与冲突约束，不生成记录）
	can := s.act(seedAct{id: "A-CAN1", termID: t, collegeID: s.mgmtID, ownerID: s.hostID, title: "校外劳动实践",
		campus: "紫霄西区", place: "西区门口集合", task: "前往社区开展环境整治", standard: "完成指定区域清理",
		notes: "因场地原因取消。", capacity: 20, startAt: tp(s.at(5, 9, 0, 0)), endAt: tp(s.at(5, 11, 0, 0)), deadline: tp(s.at(5, 9, 0, 0)),
		status: "cancelled", reason: "场地临时维修，活动取消，请改报其他场次", closedAt: tp(s.ref.Add(-1 * time.Hour)),
		createdAt: s.ref.Add(-30 * time.Hour), updatedAt: s.ref.Add(-1 * time.Hour)})
	s.exec(`INSERT INTO enrollments(id,activity_id,student_id,state,enrolled_at,ended_at,version) VALUES($1,$2,$3,'cancelled',$4,$5,2)`,
		newID("E"), can.id, "U-S02", s.ref.Add(-25*time.Hour), s.ref.Add(-1*time.Hour))

	// 草稿（允许不完整）
	s.act(seedAct{id: "A-DRAFT1", termID: t, collegeID: s.mgmtID, ownerID: s.hostID, title: "社区书屋整理",
		campus: "紫霄西区", place: "渭庄社区书屋", status: "draft", createdAt: s.ref.Add(-2 * time.Hour), updatedAt: s.ref.Add(-2 * time.Hour)})
}

func (s *seedData) seedHistory() {
	t := s.curTermID
	// ---- stu2 的三次已获批历史：120 + 120 + 135 = 375 ----
	h01 := s.act(seedAct{id: "A-H01", termID: t, collegeID: s.mgmtID, ownerID: s.hostID, title: "社区环境清洁（九月）",
		campus: "紫霄西区", place: "渭庄学生社区中心广场", task: "清理社区公共区域垃圾并分类投放", standard: "公共区域无散落垃圾",
		notes: "提供清扫工具。", capacity: 30, startAt: tp(s.at(-25, 14, 0, 0)), endAt: tp(s.at(-25, 16, 0, 0)), deadline: tp(s.at(-25, 14, 0, 0)),
		status: "closed", closedAt: tp(s.at(-25, 16, 0, 30)), openedAt: tp(s.at(-25, 13, 55, 0)), switchedOutAt: tp(s.at(-25, 15, 30, 0))})
	{
		e, r := s.enroll(h01, "U-STU2", s.at(-27, 10, 0, 0))
		s.event(e, r, h01, "U-STU2", "in", s.at(-25, 13, 55, 10), "scan")
		s.event(e, r, h01, "U-STU2", "out", s.at(-25, 16, 2, 40), "scan")
		s.setDone(r, true, "完成公共区域清扫并归还工具", s.at(-25, 16, 3, 0), "")
		s.closeRec(r, "ready", "", "", s.at(-25, 16, 0, 30))
		s.approveSeed(r, h01, "U-STU2", s.at(-25, 14, 0, 0), s.at(-25, 16, 0, 0), 120, RuleVersion, newID("D"), s.at(-25, 16, 20, 0), s.auditID, s.auditName)
	}

	h02 := s.act(seedAct{id: "A-H02", termID: t, collegeID: s.mgmtID, ownerID: s.hostID, title: "校园绿化养护（十月）",
		campus: "紫霄中区", place: "中心花园西侧绿地", task: "清除绿地杂草并清运落叶", standard: "绿地整洁，落叶清运完毕",
		notes: "提供手套与小铲。", capacity: 25, startAt: tp(s.at(-18, 9, 0, 0)), endAt: tp(s.at(-18, 11, 0, 0)), deadline: tp(s.at(-18, 9, 0, 0)),
		status: "closed", closedAt: tp(s.at(-18, 11, 0, 20)), openedAt: tp(s.at(-18, 8, 50, 0)), switchedOutAt: tp(s.at(-18, 10, 30, 0))})
	{
		e, r := s.enroll(h02, "U-STU2", s.at(-20, 9, 0, 0))
		s.event(e, r, h02, "U-STU2", "in", s.at(-18, 8, 58, 5), "scan")
		s.event(e, r, h02, "U-STU2", "out", s.at(-18, 11, 1, 15), "scan")
		s.setDone(r, true, "完成除草与落叶清运", s.at(-18, 11, 2, 0), "")
		s.closeRec(r, "ready", "", "", s.at(-18, 11, 0, 20))
		s.approveSeed(r, h02, "U-STU2", s.at(-18, 9, 0, 0), s.at(-18, 11, 0, 0), 120, RuleVersion, newID("D"), s.at(-18, 11, 10, 0), s.auditID, s.auditName)
	}

	h03 := s.act(seedAct{id: "A-H03", termID: t, collegeID: s.mgmtID, ownerID: s.hostID, title: "图书馆书架整理（十一月）",
		campus: "紫霄中区", place: "李文正图书馆三楼阅览室", task: "按索书号整理图书并擦拭书架", standard: "图书归位准确，书架无积灰",
		notes: "馆内保持安静。", capacity: 25, startAt: tp(s.at(-10, 14, 0, 0)), endAt: tp(s.at(-10, 16, 30, 0)), deadline: tp(s.at(-10, 14, 0, 0)),
		status: "closed", closedAt: tp(s.at(-10, 16, 32, 0)), openedAt: tp(s.at(-10, 13, 55, 0)), switchedOutAt: tp(s.at(-10, 16, 0, 0))})
	{
		e, r := s.enroll(h03, "U-STU2", s.at(-12, 12, 0, 0))
		s.event(e, r, h03, "U-STU2", "in", s.at(-10, 14, 0, 20), "manual")
		s.event(e, r, h03, "U-STU2", "out", s.at(-10, 16, 15, 40), "scan")
		s.setDone(r, true, "完成两个书架的图书归位", s.at(-10, 16, 16, 0), "")
		s.closeRec(r, "ready", "", "", s.at(-10, 16, 32, 0))
		s.approveSeed(r, h03, "U-STU2", s.at(-10, 14, 0, 20), s.at(-10, 16, 15, 40), 135, RuleVersion, newID("D"), s.at(-10, 16, 40, 0), s.auditID, s.auditName)
	}

	// ---- stu1 的两次已获批历史：120 + 102 = 222（104 分钟截断示例的同类） ----
	h04 := s.act(seedAct{id: "A-H04", termID: t, collegeID: s.mgmtID, ownerID: s.hostID, title: "校园清扫（十二月）",
		campus: "紫霄东区", place: "东区教学楼前广场", task: "清扫广场及周边步道垃圾", standard: "广场无散落垃圾，垃圾入桶",
		notes: "提供扫帚与垃圾袋。", capacity: 30, startAt: tp(s.at(-6, 14, 0, 0)), endAt: tp(s.at(-6, 16, 0, 0)), deadline: tp(s.at(-6, 14, 0, 0)),
		status: "closed", closedAt: tp(s.at(-6, 16, 0, 40)), openedAt: tp(s.at(-6, 13, 55, 0)), switchedOutAt: tp(s.at(-6, 15, 30, 0))})
	{
		e1, r1 := s.enroll(h04, "U-STU1", s.at(-8, 10, 0, 0))
		s.event(e1, r1, h04, "U-STU1", "in", s.at(-6, 13, 57, 20), "scan")
		s.event(e1, r1, h04, "U-STU1", "out", s.at(-6, 16, 1, 10), "scan")
		s.setDone(r1, true, "完成广场清扫并归还工具", s.at(-6, 16, 2, 0), "")
		s.closeRec(r1, "ready", "", "", s.at(-6, 16, 0, 40))
		s.approveSeed(r1, h04, "U-STU1", s.at(-6, 14, 0, 0), s.at(-6, 16, 0, 0), 120, RuleVersion, newID("D"), s.at(-6, 16, 20, 0), s.auditID, s.auditName)

		e2, r2 := s.enroll(h04, "U-S03", s.at(-8, 11, 0, 0))
		s.event(e2, r2, h04, "U-S03", "in", s.at(-6, 13, 56, 0), "scan")
		s.event(e2, r2, h04, "U-S03", "out", s.at(-6, 16, 2, 0), "scan")
		s.setDone(r2, true, "完成步道清扫", s.at(-6, 16, 2, 30), "")
		s.closeRec(r2, "ready", "", "", s.at(-6, 16, 0, 40))
		s.approveSeed(r2, h04, "U-S03", s.at(-6, 14, 0, 0), s.at(-6, 16, 0, 0), 120, RuleVersion, newID("D"), s.at(-6, 16, 20, 0), s.auditID, s.auditName)
	}

	h05 := s.act(seedAct{id: "A-H05", termID: t, collegeID: s.mgmtID, ownerID: s.hostID, title: "食堂秩序维护",
		campus: "紫霄西区", place: "渭庄餐厅二楼", task: "回收餐盘并擦拭餐桌", standard: "餐桌无油渍，餐盘分类回收",
		notes: "提供围裙。", capacity: 20, startAt: tp(s.at(-4, 11, 0, 0)), endAt: tp(s.at(-4, 13, 30, 0)), deadline: tp(s.at(-4, 11, 0, 0)),
		status: "closed", closedAt: tp(s.at(-4, 13, 30, 10)), openedAt: tp(s.at(-4, 10, 55, 0)), switchedOutAt: tp(s.at(-4, 13, 0, 0))})
	{
		e, r := s.enroll(h05, "U-STU1", s.at(-6, 9, 0, 0))
		s.event(e, r, h05, "U-STU1", "in", s.at(-4, 11, 5, 0), "scan")
		s.event(e, r, h05, "U-STU1", "out", s.at(-4, 12, 47, 30), "manual")
		s.setDone(r, true, "完成餐盘回收与餐桌清洁", s.at(-4, 13, 28, 0), "")
		s.closeRec(r, "ready", "", "", s.at(-4, 13, 30, 10))
		// 11:05:00 → 12:47:30 = 6150 秒 = 102 分 30 秒 → 向下取整 102
		s.approveSeed(r, h05, "U-STU1", s.at(-4, 11, 5, 0), s.at(-4, 12, 47, 30), 102, RuleVersion, newID("D"), s.at(-4, 13, 35, 0), s.auditID, s.auditName)
	}

	// ---- 昨天 14:00–16:00：stu2 漏签退（缺签退历史），s03 正常待认定 ----
	b01 := s.act(seedAct{id: "A-B01", termID: t, collegeID: s.mgmtID, ownerID: s.hostID, title: "渭庄社区清扫",
		campus: "紫霄西区", place: "渭庄3-4号学生社区楼下集合", task: "整理公共区域并交还工具", standard: "分区验收，工具归还",
		notes: "清扫社区楼道与绿化带，垃圾集中清运；扫帚、垃圾夹和手套由社区统一提供。", capacity: 30, startAt: tp(s.at(-1, 14, 0, 0)), endAt: tp(s.at(-1, 16, 0, 0)), deadline: tp(s.at(-1, 14, 0, 0)),
		status: "closed", closedAt: tp(s.at(-1, 16, 5, 0)), openedAt: tp(s.at(-1, 13, 52, 0)), switchedOutAt: tp(s.at(-1, 15, 50, 0))})
	{
		e1, r1 := s.enroll(b01, "U-STU2", s.at(-3, 9, 0, 0))
		s.event(e1, r1, b01, "U-STU2", "in", s.at(-1, 13, 55, 10), "scan")
		s.setDone(r1, true, "完成清扫任务，工具已交还渭庄服务站", s.at(-1, 16, 6, 0), "")
		s.closeRec(r1, "exception", "缺签退", "缺签退", s.at(-1, 16, 5, 0))
		s.hist(r1, s.at(-1, 16, 5, 0), s.hostName, "结场核对", "未采集签退，标记缺签退待核对")

		e2, r2 := s.enroll(b01, "U-S03", s.at(-3, 9, 5, 0))
		s.event(e2, r2, b01, "U-S03", "in", s.at(-1, 13, 58, 0), "scan")
		s.event(e2, r2, b01, "U-S03", "out", s.at(-1, 16, 1, 0), "scan")
		s.setDone(r2, true, "完成垃圾清运", s.at(-1, 16, 6, 0), "")
		s.closeRec(r2, "ready", "", "", s.at(-1, 16, 5, 0))
	}

	// ---- 昨天 09:00–11:00：25电商1班 30 人，27 正常 + 1 缺签退 + 1 缺两端 + 1 未完成 ----
	c01 := s.act(seedAct{id: "A-C01", termID: t, collegeID: s.mgmtID, ownerID: s.hostID, title: "校园公共区域清扫",
		campus: "紫霄东区", place: "东区活动中心北侧广场", task: "按分区清理广场及绿化带垃圾", standard: "分区验收合格，垃圾清运完毕",
		notes: "25电子商务1班集体劳动场次；按小组分区清扫，现场完成验收。", capacity: 40, startAt: tp(s.at(-1, 9, 0, 0)), endAt: tp(s.at(-1, 11, 0, 0)), deadline: tp(s.at(-1, 9, 0, 0)),
		status: "closed", closedAt: tp(s.at(-1, 11, 0, 30)), openedAt: tp(s.at(-1, 8, 50, 0)), switchedOutAt: tp(s.at(-1, 10, 30, 0))})
	{
		for i := 1; i <= 30; i++ {
			sid := fmt.Sprintf("U-C%02d", i)
			e, r := s.enroll(c01, sid, s.at(-3, 8, i, 0))
			switch {
			case i <= 27:
				s.event(e, r, c01, sid, "in", s.at(-1, 8, 55, i*2), "scan")
				s.event(e, r, c01, sid, "out", s.at(-1, 11, 1, i*2), "scan")
				s.setDone(r, true, "完成分区清扫并归还工具", s.at(-1, 11, 1, 50), "")
				s.closeRec(r, "ready", "", "", s.at(-1, 11, 0, 30))
			case i == 28:
				s.event(e, r, c01, sid, "in", s.at(-1, 8, 56, 10), "scan")
				s.setDone(r, true, "完成清扫并归还工具", s.at(-1, 11, 1, 50), "")
				s.closeRec(r, "exception", "缺签退", "缺签退", s.at(-1, 11, 0, 30))
				s.hist(r, s.at(-1, 11, 0, 30), s.hostName, "结场核对", "未采集签退，标记缺签退待核对")
			case i == 29:
				s.closeRec(r, "exception", "缺签到和签退", "缺签到和签退", s.at(-1, 11, 0, 30))
				s.hist(r, s.at(-1, 11, 0, 30), s.hostName, "结场核对", "无考勤记录，暂列无考勤待核实")
				// 演示一次围栏外签到拦截：该生曾在距场地约 642 米处尝试签到，被服务端拒绝且未写考勤
				s.exec(`INSERT INTO geo_rejections(activity_id,student_id,record_id,kind,at,result,distance_m,accuracy_m,radius_m,device_id,request_id)
					VALUES('A-C01',$1,$2,'in',$3,'out_of_range',642.5,16,200,$4,'seed')`,
					sid, r, s.at(-1, 8, 58, 30), "seed-"+strings.ToLower(sid))
			default:
				s.event(e, r, c01, sid, "in", s.at(-1, 8, 57, 5), "scan")
				s.event(e, r, c01, sid, "out", s.at(-1, 11, 2, 10), "scan")
				s.setDone(r, false, "", s.at(-1, 11, 2, 30), "中途离岗，未完成分区任务")
				s.closeRec(r, "exception", "未完成任务", "未完成任务：中途离岗，未完成分区任务", s.at(-1, 11, 0, 30))
			}
		}
	}

	// ---- 昨天 15:00–17:00：机电学院场次（跨院隔离用） ----
	d01 := s.act(seedAct{id: "A-D01", termID: t, collegeID: s.mechID, ownerID: s.host2ID, title: "教学楼周边环境整理",
		campus: "紫霄东区", place: "机电楼前广场", task: "清理机电楼周边垃圾与杂草", standard: "楼前区域整洁无杂物",
		notes: "机电学院劳动教育专场，仅面向机电学院学生。", capacity: 30, startAt: tp(s.at(-1, 15, 0, 0)), endAt: tp(s.at(-1, 17, 0, 0)), deadline: tp(s.at(-1, 15, 0, 0)),
		status: "closed", closedAt: tp(s.at(-1, 17, 0, 20)), openedAt: tp(s.at(-1, 14, 50, 0)), switchedOutAt: tp(s.at(-1, 16, 30, 0))})
	{
		for i := 1; i <= 3; i++ {
			sid := fmt.Sprintf("U-D%02d", i)
			e, r := s.enroll(d01, sid, s.at(-3, 14, i, 0))
			s.event(e, r, d01, sid, "in", s.at(-1, 14, 57, i*10), "scan")
			s.event(e, r, d01, sid, "out", s.at(-1, 17, 2, i*5), "scan")
			s.setDone(r, true, "完成楼前区域清理", s.at(-1, 17, 3, 0), "")
			s.closeRec(r, "ready", "", "", s.at(-1, 17, 0, 20))
			s.approveSeed(r, d01, sid, s.at(-1, 15, 0, 0), s.at(-1, 17, 0, 0), 120, RuleVersion, newID("D"), s.at(-1, 17, 10, 0), s.host2Name, s.host2Name)
		}
	}

	// ---- 正在签到的现场场次：今天此刻前 5 分钟开场，60 分钟后结束 ----
	liveStart := s.ref.Add(-5 * time.Minute)
	liveEnd := liveStart.Add(60 * time.Minute)
	liveOpen := s.ref.Add(-3 * time.Minute)
	live := s.act(seedAct{id: "A-LIVE1", termID: t, collegeID: s.mgmtID, ownerID: s.hostID, title: "图书馆志愿引导",
		campus: "紫霄中区", place: "李文正图书馆一楼大厅", task: "引导同学有序入馆并整理还书车", standard: "入馆秩序良好，还书车按序整理",
		notes: "现场场次：已开场，正在进行签到。", capacity: 20, startAt: tp(liveStart), endAt: tp(liveEnd), deadline: tp(liveStart),
		status: "in", openedAt: tp(liveOpen), createdAt: s.ref.Add(-24 * time.Hour), updatedAt: liveOpen})
	{
		for _, sid := range []string{"U-STU1", "U-S02", "U-S04", "U-C02"} {
			e, r := s.enroll(live, sid, s.ref.Add(-20*time.Hour))
			switch sid {
			case "U-S02":
				s.event(e, r, live, sid, "in", s.ref.Add(-130*time.Second), "scan")
			case "U-S04":
				s.event(e, r, live, sid, "in", s.ref.Add(-100*time.Second), "manual")
			case "U-C02":
				s.event(e, r, live, sid, "in", s.ref.Add(-70*time.Second), "scan")
			}
		}
	}
}

func (s *seedData) seedPrevTerm() {
	t := s.prevTermID
	old := s.act(seedAct{id: "A-OLD1", termID: t, collegeID: s.mgmtID, ownerID: s.hostID, title: "社区公益劳动（上学期）",
		campus: "紫霄西区", place: "渭庄学生社区", task: "社区环境集中整治", standard: "按分区完成整治并通过验收",
		notes: "往期劳动教育场次，按当时规则单独归档。", capacity: 30,
		startAt: tp(s.at(-150, 8, 0, 0)), endAt: tp(s.at(-150, 16, 0, 0)), deadline: tp(s.at(-150, 8, 0, 0)),
		status: "closed", closedAt: tp(s.at(-150, 16, 0, 30)), openedAt: tp(s.at(-150, 7, 50, 0)), switchedOutAt: tp(s.at(-150, 15, 30, 0))})
	{
		// 注意：A-OLD1 属于上一学期（d-150），学期起止为 d-220 ~ d-130。
		e, r := s.enroll(old, "U-S05", s.at(-152, 9, 0, 0))
		s.event(e, r, old, "U-S05", "in", s.at(-150, 7, 58, 40), "scan")
		s.event(e, r, old, "U-S05", "out", s.at(-150, 16, 5, 10), "scan")
		s.setDone(r, true, "完成社区环境集中整治", s.at(-150, 16, 6, 0), "")
		s.closeRec(r, "ready", "", "", s.at(-150, 16, 0, 30))
		decID := "D-OLD1"
		s.approveSeed(r, old, "U-S05", s.at(-150, 8, 0, 0), s.at(-150, 16, 0, 0), 480, "DEMO-0", decID, s.at(-150, 16, 20, 0), s.auditID, s.auditName)

		// 上学期已授分（保留旧规则决定，不随本学期变化）
		s.exec(`INSERT INTO students_term(term_id,student_id,minutes_total,credit_state,credit_hundredths,basis_decision_ids,credit_reason,credit_actor,revision,version,updated_at)
			VALUES($1,'U-S05',480,'granted',50,$2::jsonb,'按 DEMO-0 认定','周文清',1,1,$3)`, t, fmt.Sprintf(`["%s"]`, decID), s.at(-150, 16, 30, 0))
		s.exec(`INSERT INTO credit_decisions(id,term_id,student_id,revision,action,credit_hundredths,state_before,state_after,basis_decision_ids,rule_version,reason,actor_id,actor_name,created_at)
			VALUES($1,$2,'U-S05',1,'grant',50,'eligible','granted',$3::jsonb,'DEMO-0','上学期达标认定', $4,'周文清',$5)`,
			"CD-OLD1", t, fmt.Sprintf(`["%s"]`, decID), s.auditID, s.at(-150, 16, 30, 0))
		s.exec(`INSERT INTO students_term(term_id,student_id,minutes_total,credit_state,version,updated_at) VALUES($1,'U-S06',0,'below',1,$2)`, t, s.at(-150, 17, 0, 0))
	}
}

// seedRosterCredits 依据本学期的有效决定为全部学生建立名册与学分行。
func (s *seedData) seedRosterCredits() {
	if s.err != nil {
		return
	}
	rows, err := s.tx.Query(s.ctx, `
		SELECT u.id, COALESCE(SUM(d.minutes) FILTER (WHERE d.action='approve'),0)
		FROM users u
		LEFT JOIN records r ON r.student_id = u.id AND r.term_id = $1
		LEFT JOIN decisions d ON d.id = r.current_decision_id
		WHERE u.role='student'
		GROUP BY u.id ORDER BY u.id`, s.curTermID)
	if err != nil {
		s.err = err
		return
	}
	type st struct {
		id      string
		minutes int
	}
	var list []st
	for rows.Next() {
		var x st
		if err := rows.Scan(&x.id, &x.minutes); err != nil {
			s.err = err
			rows.Close()
			return
		}
		list = append(list, x)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		s.err = err
		return
	}
	for _, x := range list {
		state := "below"
		if x.minutes >= TargetMinutes {
			state = "eligible"
		}
		s.exec(`INSERT INTO students_term(term_id,student_id,minutes_total,credit_state,version,updated_at) VALUES($1,$2,$3,$4,1,$5)`,
			s.curTermID, x.id, x.minutes, state, s.ref)
	}
}
