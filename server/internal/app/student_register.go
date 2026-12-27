package app

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"golang.org/x/crypto/bcrypt"
)

// ParsedStudentID 对应莆田学院官方 12 位学号编码规则：
// 入学年份(4) + 身份类别码(1) + 院系代码(2) + 专业代码(2) + 班级代码(1) + 顺序号(2)
type ParsedStudentID struct {
	Raw        string `json:"student_no"`
	Year       int    `json:"year"`
	Grade      string `json:"grade"`
	GradeShort string `json:"grade_short"`
	TypeCode   string `json:"type_code"`
	StudyType  string `json:"study_type"`
	DeptCode   string `json:"dept_code"`
	MajorCode  string `json:"major_code"`
	ClassNo    int    `json:"class_no"`
	ClassLabel string `json:"class_label"`
	SeqNo      string `json:"seq_no"`
}

var ptuStudentIDRe = regexp.MustCompile(`^\d{12}$`)

var ptuStudyTypes = map[string]string{
	"1": "普通全日制本科",
	"2": "专业型硕士",
	"3": "博士研究生",
	"4": "专升本",
}

// ParsePutianStudentID 校验并按莆田学院官方 12 位学号规则解析年级、类型、院系/专业代码、班号与序号。
func ParsePutianStudentID(raw string) (*ParsedStudentID, error) {
	s := strings.TrimSpace(raw)
	if !ptuStudentIDRe.MatchString(s) {
		return nil, errValidation("student_no", "请输入 12 位数字学号")
	}
	year, err := strconv.Atoi(s[0:4])
	if err != nil || year < 2015 || year > 2035 {
		return nil, errValidation("student_no", "学号前 4 位入学年份无效")
	}
	typeCode := s[4:5]
	studyType, ok := ptuStudyTypes[typeCode]
	if !ok {
		return nil, errValidation("student_no", "学号第 5 位身份类别码无效（本科为 1，专升本为 4）")
	}
	classNo, err := strconv.Atoi(s[9:10])
	if err != nil || classNo < 1 || classNo > 9 {
		return nil, errValidation("student_no", "学号第 10 位班级代码无效")
	}
	seqStr := s[10:12]
	if seqStr == "00" {
		return nil, errValidation("student_no", "学号末两位顺序号无效")
	}
	return &ParsedStudentID{
		Raw:        s,
		Year:       year,
		Grade:      fmt.Sprintf("%d级", year),
		GradeShort: s[2:4],
		TypeCode:   typeCode,
		StudyType:  studyType,
		DeptCode:   s[5:7],
		MajorCode:  s[7:9],
		ClassNo:    classNo,
		ClassLabel: fmt.Sprintf("%d班", classNo),
		SeqNo:      seqStr,
	}, nil
}

// lookupStudentIDMapping 查询院系/专业代码对照表（优先精确匹配 dept+major，其次匹配 dept）。
func lookupStudentIDMapping(ctx context.Context, q DBTX, deptCode, majorCode string) (map[string]any, error) {
	var collegeID, collegeName, majorName, mCode string
	err := q.QueryRow(ctx, `
		SELECT m.college_id, col.name, m.major_name, m.major_code
		FROM student_id_mappings m
		JOIN colleges col ON col.id = m.college_id
		WHERE m.dept_code = $1 AND (m.major_code = $2 OR m.major_code = '')
		ORDER BY CASE WHEN m.major_code = $2 THEN 0 ELSE 1 END
		LIMIT 1`, deptCode, majorCode).Scan(&collegeID, &collegeName, &majorName, &mCode)
	if isNoRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"college_id":   collegeID,
		"college_name": collegeName,
		"major_name":   majorName,
		"exact":        mCode == majorCode,
	}, nil
}

// authMeta：GET /api/v1/auth/meta 返回学院列表供注册选择。
func (r *readCtx) authMeta() (any, error) {
	ctx := r.ctx()
	term, err := r.App.currentTerm(ctx, r.tx)
	if err != nil {
		return nil, err
	}
	rows, err := r.tx.Query(ctx, `SELECT id, name FROM colleges WHERE id<>'ORG-PTU' ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	colleges := make([]map[string]any, 0, 16)
	for rows.Next() {
		var id, name string
		if err := rows.Scan(&id, &name); err != nil {
			return nil, err
		}
		colleges = append(colleges, map[string]any{"id": id, "name": name})
	}
	return map[string]any{
		"ok":       true,
		"colleges": colleges, "is_demo": term.IsDemo,
		"registration_colleges": registrationColleges,
	}, rows.Err()
}

// parseStudentID：GET /api/v1/auth/parse-student-id?student_no=...
func (r *readCtx) parseStudentID() (any, error) {
	raw := strings.TrimSpace(r.c.Query("student_no"))
	parsed, err := ParsePutianStudentID(raw)
	if err != nil {
		return nil, err
	}
	mapping, err := lookupStudentIDMapping(r.ctx(), r.tx, parsed.DeptCode, parsed.MajorCode)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"ok":      true,
		"parsed":  parsed,
		"mapping": mapping,
	}, nil
}

func normalizeMajor(s string) string {
	return strings.TrimSuffix(strings.Join(strings.Fields(s), ""), "专业")
}

func resolveOrCreateCollege(ctx context.Context, tx pgx.Tx, collegeID, collegeName string) (string, string, error) {
	collegeID = strings.TrimSpace(collegeID)
	collegeName = strings.TrimSpace(collegeName)
	if collegeID == schoolOrg || collegeName == "莆田学院" {
		return "", "", errValidation("college_id", "请选择所属学院")
	}
	if collegeID != "" {
		var name string
		err := tx.QueryRow(ctx, `SELECT name FROM colleges WHERE id=$1`, collegeID).Scan(&name)
		if err == nil {
			return collegeID, name, nil
		}
		if !isNoRows(err) {
			return "", "", err
		}
	}
	if collegeName == "" {
		return "", "", errValidation("college_name", "请选择所属学院")
	}
	if utf8.RuneCountInString(collegeName) > 40 {
		return "", "", errValidation("college_name", "学院名称过长")
	}
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, collegeName); err != nil {
		return "", "", err
	}
	var id string
	err := tx.QueryRow(ctx, `SELECT id FROM colleges WHERE name=$1`, collegeName).Scan(&id)
	if err == nil {
		return id, collegeName, nil
	}
	if !isNoRows(err) {
		return "", "", err
	}
	id = newID("COL")
	if _, err := tx.Exec(ctx, `INSERT INTO colleges(id,name) VALUES($1,$2) ON CONFLICT (id) DO NOTHING`, id, collegeName); err != nil {
		return "", "", err
	}
	return id, collegeName, nil
}

func resolveOrCreateClass(ctx context.Context, tx pgx.Tx, collegeID, className string) (string, error) {
	var id string
	err := tx.QueryRow(ctx, `SELECT id FROM classes WHERE college_id=$1 AND name=$2`, collegeID, className).Scan(&id)
	if err == nil {
		return id, nil
	}
	if !isNoRows(err) {
		return "", err
	}
	id = newID("CLS")
	err = tx.QueryRow(ctx, `
		INSERT INTO classes(id, name, college_id, sort)
		VALUES($1, $2, $3, 100)
		ON CONFLICT (college_id, name) DO UPDATE SET name=EXCLUDED.name
		RETURNING id`, id, className, collegeID).Scan(&id)
	return id, err
}

// handleRegister：POST /api/v1/auth/register
// 使用 PTU  12 位学号注册并自动解析绑定年级、类型与班级。
func (a *App) handleRegister(w *writeCtx) (any, error) {
	var in struct {
		ActivationCode string `json:"activation_code"`
		StudentNo      string `json:"student_no"`
		Name           string `json:"name"`
		Password       string `json:"password"`
		CollegeID      string `json:"college_id"`
		CollegeName    string `json:"college_name"`
		Major          string `json:"major"`
		ClassName      string `json:"class_name"`
	}
	if err := w.bind(&in); err != nil {
		return nil, err
	}
	parsed, err := ParsePutianStudentID(in.StudentNo)
	if err != nil {
		return nil, err
	}
	name := strings.TrimSpace(in.Name)
	if n := utf8.RuneCountInString(name); n < 2 || n > 20 {
		return nil, errValidation("name", "请输入真实姓名（2–20 个字）")
	}
	if len(in.Password) < 6 || len(in.Password) > 72 {
		return nil, errValidation("password", "密码长度须为 6–72 位")
	}
	ctx := w.ctx()
	term, err := w.currentTerm()
	if err != nil {
		return nil, err
	}
	collegeID, collegeName, major := strings.TrimSpace(in.CollegeID), strings.TrimSpace(in.CollegeName), in.Major
	className := ""
	if !term.IsDemo {
		var hash string
		err = w.tx.QueryRow(ctx, `SELECT college_id,major,class_name,activation_hash FROM student_registry WHERE student_no=$1 AND name=$2 FOR UPDATE`, parsed.Raw, name).Scan(&collegeID, &major, &className, &hash)
		if err != nil && !isNoRows(err) {
			return nil, err
		}
		if err != nil || bcrypt.CompareHashAndPassword([]byte(hash), []byte(strings.TrimSpace(in.ActivationCode))) != nil {
			return nil, errValidation("activation_code", "学籍信息或激活码不匹配")
		}
	} else {
		mapping, err := lookupStudentIDMapping(ctx, w.tx, parsed.DeptCode, parsed.MajorCode)
		if err != nil {
			return nil, err
		}
		if mapping != nil {
			if collegeID == "" && collegeName == "" || mapping["exact"] == true {
				collegeID, _ = mapping["college_id"].(string)
				collegeName, _ = mapping["college_name"].(string)
			}
			if mapped, _ := mapping["major_name"].(string); mapped != "" && (major == "" || mapping["exact"] == true) {
				major = mapped
			}
		}
		if collegeID != "" {
			var canonical string
			err := w.tx.QueryRow(ctx, "SELECT name FROM colleges WHERE id=$1", collegeID).Scan(&canonical)
			if err != nil && !isNoRows(err) {
				return nil, err
			}
			if err != nil || (collegeName != "" && collegeName != canonical) {
				return nil, errValidation("college_id", "请重新选择学院")
			}
			collegeName = canonical
		}
		if !offersMajor(collegeName, normalizeMajor(major)) && !(mapping != nil && mapping["exact"] == true && mapping["major_name"] == major && major != "") {
			return nil, errValidation("major", "请选择该学院的专业")
		}
	}
	major = normalizeMajor(major)
	if n := utf8.RuneCountInString(major); n < 2 || n > 30 {
		return nil, errValidation("major", "请选择所属专业")
	}
	colID, _, err := resolveOrCreateCollege(ctx, w.tx, collegeID, collegeName)
	if err != nil {
		return nil, err
	}

	if className == "" {
		className = fmt.Sprintf("%s%s%d班", parsed.GradeShort, major, parsed.ClassNo)
	}
	if utf8.RuneCountInString(className) > 40 {
		return nil, errValidation("class_name", "班级名称过长")
	}
	// 检查学号或账号是否已被注册
	var exists int
	if err := w.tx.QueryRow(ctx, `SELECT count(*) FROM users WHERE account=$1 OR student_no=$1`, parsed.Raw).Scan(&exists); err != nil {
		return nil, err
	}
	if exists > 0 {
		return nil, errConflict("ACCOUNT_EXISTS", "该学号已注册，请直接登录", nil)
	}
	classID, err := resolveOrCreateClass(ctx, w.tx, colID, className)
	if err != nil {
		return nil, err
	}
	pwHash, err := bcrypt.GenerateFromPassword([]byte(in.Password), bcrypt.DefaultCost)
	if err != nil {
		return nil, errInternal("密码加密失败")
	}
	uid := "U-" + parsed.Raw
	if _, err := w.tx.Exec(ctx, `
		INSERT INTO users(id, account, name, role, college_id, class_id, password_hash, is_demo, student_no, major, grade, study_type, created_at,registry_verified)
		VALUES($1, $2, $3, 'student', $4, $5, $6, false, $2, $7, $8, $9, $10,$11)`,
		uid, parsed.Raw, name, colID, classID, string(pwHash), major, parsed.Grade, parsed.StudyType, w.now, !term.IsDemo); err != nil {
		return nil, err
	}

	if _, err := w.tx.Exec(ctx, `
		INSERT INTO students_term(term_id, student_id, minutes_total, credit_state, credit_hundredths, updated_at)
		VALUES($1, $2, 0, 'below', 0, $3)
		ON CONFLICT (term_id, student_id) DO NOTHING`, term.ID, uid, w.now); err != nil {
		return nil, err
	}
	token := newToken()
	if _, err := w.tx.Exec(ctx, `INSERT INTO sessions(token, user_id, created_at, expires_at,student_client) VALUES($1, $2, $3, $4,$5)`,
		token, uid, w.now, w.now.Add(a.Cfg.SessionTTL), studentClient(w)); err != nil {
		return nil, err
	}
	u, err := loadUserByID(ctx, w.tx, uid)
	if err != nil {
		return nil, err
	}
	_ = writeAudit(ctx, w.tx, w.now, uid, name, "register", "user", uid, map[string]any{
		"student_no": parsed.Raw,
		"grade":      parsed.Grade,
		"study_type": parsed.StudyType,
		"dept_code":  parsed.DeptCode,
		"major_code": parsed.MajorCode,
		"class_name": className,
	}, w.requestID)
	return map[string]any{
		"ok":          true,
		"token":       token,
		"user":        userJSON(u, term),
		"parsed":      parsed,
		"term":        termJSON(term),
		"rule":        ruleJSON(term),
		"server_time": FormatTime(w.now, w.Loc),
	}, nil
}
