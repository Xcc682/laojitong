package app

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

const schemaSQL = `
CREATE TABLE IF NOT EXISTS meta (
  key text PRIMARY KEY,
  value text NOT NULL
);

CREATE TABLE IF NOT EXISTS terms (
  id text PRIMARY KEY,
  name text NOT NULL,
  start_date date NOT NULL,
  end_date date NOT NULL,
  rule_version text NOT NULL,
  target_minutes int NOT NULL,
  credit_hundredths int NOT NULL,
  is_demo boolean NOT NULL DEFAULT true
);

CREATE TABLE IF NOT EXISTS colleges (
  id text PRIMARY KEY,
  name text NOT NULL
);

CREATE TABLE IF NOT EXISTS classes (
  id text PRIMARY KEY,
  name text NOT NULL,
  college_id text NOT NULL REFERENCES colleges(id),
  sort int NOT NULL DEFAULT 0,
  UNIQUE (college_id, name)
);

CREATE TABLE IF NOT EXISTS users (
  id text PRIMARY KEY,
  account text UNIQUE NOT NULL,
  name text NOT NULL,
  role text NOT NULL CHECK (role IN ('admin','host','audit','student')),
  college_id text NOT NULL REFERENCES colleges(id),
  class_id text REFERENCES classes(id),
  password_hash text NOT NULL,
  is_demo boolean NOT NULL DEFAULT true,
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS students_term (
  term_id text NOT NULL REFERENCES terms(id),
  student_id text NOT NULL REFERENCES users(id),
  minutes_total int NOT NULL DEFAULT 0,
  credit_state text NOT NULL DEFAULT 'below' CHECK (credit_state IN ('below','eligible','granted','pending','revoked')),
  credit_hundredths int NOT NULL DEFAULT 0,
  basis_decision_ids jsonb NOT NULL DEFAULT '[]'::jsonb,
  credit_reason text NOT NULL DEFAULT '',
  credit_actor text NOT NULL DEFAULT '',
  revision int NOT NULL DEFAULT 0,
  version int NOT NULL DEFAULT 1,
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (term_id, student_id)
);

CREATE TABLE IF NOT EXISTS activities (
  id text PRIMARY KEY,
  term_id text NOT NULL REFERENCES terms(id),
  college_id text NOT NULL REFERENCES colleges(id),
  owner_id text NOT NULL REFERENCES users(id),
  title text NOT NULL DEFAULT '',
  campus text NOT NULL DEFAULT '',
  place text NOT NULL DEFAULT '',
  task text NOT NULL DEFAULT '',
  standard text NOT NULL DEFAULT '',
  notes text NOT NULL DEFAULT '',
  capacity int NOT NULL DEFAULT 0,
  start_at timestamptz,
  end_at timestamptz,
  deadline timestamptz,
  status text NOT NULL DEFAULT 'draft' CHECK (status IN ('draft','published','in','out','closed','cancelled')),
  reason text NOT NULL DEFAULT '',
  closed_at timestamptz,
  opened_at timestamptz,
  switched_out_at timestamptz,
  created_at timestamptz NOT NULL,
  updated_at timestamptz NOT NULL,
  version int NOT NULL DEFAULT 1,
  geo_lat double precision,
  geo_lng double precision,
  geo_radius_m int NOT NULL DEFAULT 150,
  attendance_mode text NOT NULL DEFAULT 'code' CHECK (attendance_mode IN ('code','qr'))
);
CREATE INDEX IF NOT EXISTS idx_activities_college_start ON activities(college_id, start_at);
CREATE INDEX IF NOT EXISTS idx_activities_owner_status ON activities(owner_id, status);

-- 多签到围栏：一处活动可有多个独立的圆形范围，按 sort_order 排序。
CREATE TABLE IF NOT EXISTS activity_fences (
  id text PRIMARY KEY,
  activity_id text NOT NULL REFERENCES activities(id) ON DELETE CASCADE,
  name text NOT NULL,
  lat double precision NOT NULL,
  lng double precision NOT NULL,
  radius_m int NOT NULL,
  sort_order int NOT NULL DEFAULT 0,
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_activity_fences_activity ON activity_fences(activity_id, sort_order, id);

CREATE TABLE IF NOT EXISTS enrollments (
  id text PRIMARY KEY,
  activity_id text NOT NULL REFERENCES activities(id),
  student_id text NOT NULL REFERENCES users(id),
  state text NOT NULL CHECK (state IN ('active','left','cancelled','pending','rejected','expired')),
  enrolled_at timestamptz NOT NULL,
  ended_at timestamptz,
  version int NOT NULL DEFAULT 1,
  last_action text NOT NULL DEFAULT '',
  UNIQUE (activity_id, student_id)
);
CREATE INDEX IF NOT EXISTS idx_enrollments_student_state ON enrollments(student_id, state);
CREATE INDEX IF NOT EXISTS idx_enrollments_activity_state ON enrollments(activity_id, state);

CREATE TABLE IF NOT EXISTS records (
  id text PRIMARY KEY,
  enrollment_id text NOT NULL UNIQUE REFERENCES enrollments(id) ON DELETE CASCADE,
  activity_id text NOT NULL REFERENCES activities(id),
  student_id text NOT NULL REFERENCES users(id),
  term_id text NOT NULL REFERENCES terms(id),
  status text NOT NULL DEFAULT 'active' CHECK (status IN ('active','exception','ready','submitted','returned','verified','approved','rejected')),
  completion text NOT NULL DEFAULT 'pending' CHECK (completion IN ('pending','done','fail')),
  completion_note text NOT NULL DEFAULT '',
  anomaly text NOT NULL DEFAULT '',
  case_note text NOT NULL DEFAULT '',
  proposed_start timestamptz,
  proposed_end timestamptz,
  verified_start timestamptz,
  verified_end timestamptz,
  evidence text NOT NULL DEFAULT '',
  reason text NOT NULL DEFAULT '',
  active_case_id text,
  current_decision_id text,
  minutes int NOT NULL DEFAULT 0,
  revision int NOT NULL DEFAULT 0,
  created_at timestamptz NOT NULL,
  updated_at timestamptz NOT NULL,
  version int NOT NULL DEFAULT 1
);
-- 带队时长独立于报名。普通记录仍受报名外键约束，带队记录每场每人最多一条。
ALTER TABLE records ALTER COLUMN enrollment_id DROP NOT NULL;
CREATE UNIQUE INDEX IF NOT EXISTS idx_records_leader_once ON records(activity_id,student_id) WHERE enrollment_id IS NULL;
CREATE INDEX IF NOT EXISTS idx_records_activity_status ON records(activity_id, status);
CREATE INDEX IF NOT EXISTS idx_records_student_term ON records(student_id, term_id);
CREATE INDEX IF NOT EXISTS idx_records_status ON records(status);

CREATE TABLE IF NOT EXISTS attendance_events (
  id text PRIMARY KEY,
  enrollment_id text NOT NULL REFERENCES enrollments(id) ON DELETE CASCADE,
  record_id text NOT NULL REFERENCES records(id) ON DELETE CASCADE,
  activity_id text NOT NULL,
  student_id text NOT NULL,
  kind text NOT NULL CHECK (kind IN ('in','out')),
  server_at timestamptz NOT NULL,
  input_method text NOT NULL CHECK (input_method IN ('scan','manual')),
  round_id text NOT NULL,
  request_id text NOT NULL DEFAULT '',
  lat double precision,
  lng double precision,
  accuracy_m double precision,
  distance_m double precision,
  geo_status text NOT NULL DEFAULT '',
  device_id text NOT NULL DEFAULT '',
  UNIQUE (enrollment_id, kind)
);

-- 定位/设备防作弊拦截记录（追加式；因失败请求的主事务会回滚，写入走独立连接，故不设外键避免行锁阻塞）
CREATE TABLE IF NOT EXISTS geo_rejections (
  id bigserial PRIMARY KEY,
  activity_id text NOT NULL,
  student_id text NOT NULL,
  record_id text NOT NULL DEFAULT '',
  kind text NOT NULL,
  at timestamptz NOT NULL,
  result text NOT NULL,
  distance_m double precision,
  accuracy_m double precision,
  radius_m int NOT NULL DEFAULT 0,
  device_id text NOT NULL DEFAULT '',
  request_id text NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_geo_rejections_record ON geo_rejections(record_id, at DESC, id DESC);
CREATE INDEX IF NOT EXISTS idx_geo_rejections_activity ON geo_rejections(activity_id, at DESC);

CREATE TABLE IF NOT EXISTS code_rounds (
  id text PRIMARY KEY,
  activity_id text NOT NULL REFERENCES activities(id),
  kind text NOT NULL CHECK (kind IN ('in','out')),
  code text NOT NULL,
  method text NOT NULL DEFAULT 'code',
  qr_token text NOT NULL DEFAULT '',
  created_at timestamptz NOT NULL,
  expires_at timestamptz NOT NULL,
  invalidated_at timestamptz
);
CREATE INDEX IF NOT EXISTS idx_code_rounds_activity ON code_rounds(activity_id, kind);

CREATE TABLE IF NOT EXISTS cases (
  id text PRIMARY KEY,
  record_id text NOT NULL REFERENCES records(id) ON DELETE CASCADE,
  state text NOT NULL CHECK (state IN ('SUBMITTED','NEEDS_INFO','VERIFIED','RESOLVED','REJECTED')),
  version int NOT NULL DEFAULT 1,
  created_by text NOT NULL,
  created_at timestamptz NOT NULL,
  updated_at timestamptz NOT NULL,
  proposed_start timestamptz,
  proposed_end timestamptz,
  student_note text NOT NULL DEFAULT '',
  verified_start timestamptz,
  verified_end timestamptz,
  verified_by text,
  verified_at timestamptz,
  evidence text NOT NULL DEFAULT '',
  return_note text NOT NULL DEFAULT '',
  returned_by text,
  returned_at timestamptz,
  resolved_at timestamptz,
  resolution text NOT NULL DEFAULT '',
  resolution_note text NOT NULL DEFAULT ''
);
CREATE UNIQUE INDEX IF NOT EXISTS uq_cases_inflight ON cases(record_id) WHERE state IN ('SUBMITTED','NEEDS_INFO','VERIFIED');
CREATE INDEX IF NOT EXISTS idx_cases_record ON cases(record_id);

CREATE TABLE IF NOT EXISTS case_events (
  id bigserial PRIMARY KEY,
  case_id text NOT NULL REFERENCES cases(id) ON DELETE CASCADE,
  record_id text NOT NULL,
  at timestamptz NOT NULL,
  actor_id text NOT NULL,
  actor_name text NOT NULL,
  actor_role text NOT NULL,
  action text NOT NULL,
  note text NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS record_history (
  id bigserial PRIMARY KEY,
  record_id text NOT NULL REFERENCES records(id) ON DELETE CASCADE,
  at timestamptz NOT NULL,
  actor text NOT NULL,
  action text NOT NULL,
  note text NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_record_history_record ON record_history(record_id, id);

CREATE TABLE IF NOT EXISTS decisions (
  id text PRIMARY KEY,
  record_id text NOT NULL REFERENCES records(id) ON DELETE CASCADE,
  activity_id text NOT NULL,
  student_id text NOT NULL,
  term_id text NOT NULL,
  revision int NOT NULL,
  action text NOT NULL CHECK (action IN ('approve','reject')),
  start_at timestamptz,
  end_at timestamptz,
  source text NOT NULL DEFAULT '',
  minutes int NOT NULL DEFAULT 0,
  rule_version text NOT NULL,
  reason text NOT NULL DEFAULT '',
  case_id text,
  actor_id text NOT NULL,
  actor_name text NOT NULL,
  created_at timestamptz NOT NULL,
  UNIQUE (record_id, revision)
);

CREATE TABLE IF NOT EXISTS credit_decisions (
  id text PRIMARY KEY,
  term_id text NOT NULL,
  student_id text NOT NULL,
  revision int NOT NULL,
  action text NOT NULL CHECK (action IN ('grant','revoke')),
  credit_hundredths int NOT NULL,
  state_before text NOT NULL,
  state_after text NOT NULL,
  basis_decision_ids jsonb NOT NULL DEFAULT '[]'::jsonb,
  rule_version text NOT NULL,
  reason text NOT NULL DEFAULT '',
  actor_id text NOT NULL,
  actor_name text NOT NULL,
  created_at timestamptz NOT NULL,
  UNIQUE (term_id, student_id, revision)
);

CREATE TABLE IF NOT EXISTS audit_logs (
  id bigserial PRIMARY KEY,
  at timestamptz NOT NULL,
  actor_id text NOT NULL,
  actor_name text NOT NULL,
  action text NOT NULL,
  object_type text NOT NULL DEFAULT '',
  object_id text NOT NULL DEFAULT '',
  detail jsonb NOT NULL DEFAULT '{}'::jsonb,
  request_id text NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS request_keys (
  account_id text NOT NULL,
  key text NOT NULL,
  endpoint text NOT NULL,
  request_hash text NOT NULL,
  status_code int NOT NULL DEFAULT 0,
  response jsonb,
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (account_id, key)
);

CREATE TABLE IF NOT EXISTS sessions (
  token text PRIMARY KEY,
  user_id text NOT NULL REFERENCES users(id),
  created_at timestamptz NOT NULL,
  expires_at timestamptz NOT NULL
);

ALTER TABLE sessions ADD COLUMN IF NOT EXISTS student_client text NOT NULL DEFAULT '';
CREATE TABLE IF NOT EXISTS student_profiles (
 user_id text PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
 avatar_jpeg bytea NOT NULL,
 wechat_id_hash text UNIQUE,
 updated_at timestamptz NOT NULL DEFAULT now()
);

-- 已有演示库的幂等增量迁移（新库同样执行，均无副作用）
DO $migration$
BEGIN
  IF EXISTS (SELECT 1 FROM pg_constraint WHERE conrelid='users'::regclass AND conname='users_role_check'
             AND pg_get_constraintdef(oid) NOT LIKE '%admin%') THEN
    ALTER TABLE users DROP CONSTRAINT users_role_check;
    ALTER TABLE users ADD CONSTRAINT users_role_check CHECK (role IN ('admin','host','audit','student'));
    -- 只升级已初始化的演示库，保留原有账号、历史记录和权限。
    INSERT INTO users(id,account,name,role,college_id,password_hash,is_demo)
      SELECT 'U-ADMIN','admin','学院管理员','admin',college_id,password_hash,true FROM users
      WHERE id='U-HOST' AND account='host' AND role='host' AND is_demo
        AND NOT EXISTS (SELECT 1 FROM terms WHERE NOT is_demo)
      ON CONFLICT DO NOTHING;
  END IF;
  CREATE TABLE IF NOT EXISTS activity_leaders (
    activity_id text NOT NULL REFERENCES activities(id) ON DELETE CASCADE,
    student_id text NOT NULL REFERENCES users(id),
    PRIMARY KEY (activity_id,student_id)
  );
  IF EXISTS (SELECT 1 FROM pg_attribute WHERE attrelid='activities'::regclass AND attname='leader_id' AND NOT attisdropped) THEN
    INSERT INTO activity_leaders(activity_id,student_id)
      SELECT id,leader_id FROM activities WHERE leader_id IS NOT NULL ON CONFLICT DO NOTHING;
    ALTER TABLE activities DROP COLUMN leader_id;
  END IF;
END $migration$;
CREATE INDEX IF NOT EXISTS activity_leaders_student ON activity_leaders(student_id,activity_id);
ALTER TABLE activities ADD COLUMN IF NOT EXISTS signup_start timestamptz;
ALTER TABLE enrollments ADD COLUMN IF NOT EXISTS last_action text NOT NULL DEFAULT '';
DO $signup$
BEGIN
 IF EXISTS (SELECT 1 FROM pg_constraint WHERE conrelid='enrollments'::regclass AND conname='enrollments_state_check'
    AND pg_get_constraintdef(oid) NOT LIKE '%pending%') THEN
  ALTER TABLE enrollments DROP CONSTRAINT enrollments_state_check;
  ALTER TABLE enrollments ADD CONSTRAINT enrollments_state_check CHECK (state IN ('active','left','cancelled','pending','rejected','expired'));
 END IF;
END $signup$;
ALTER TABLE activities ADD COLUMN IF NOT EXISTS geo_lat double precision;
ALTER TABLE activities ADD COLUMN IF NOT EXISTS geo_lng double precision;
ALTER TABLE activities ADD COLUMN IF NOT EXISTS geo_radius_m int NOT NULL DEFAULT 150;
ALTER TABLE activities ADD COLUMN IF NOT EXISTS attendance_mode text NOT NULL DEFAULT 'code';
ALTER TABLE activities ADD COLUMN IF NOT EXISTS cover_url text NOT NULL DEFAULT '';
ALTER TABLE activities ADD COLUMN IF NOT EXISTS completion_photo_url text NOT NULL DEFAULT '';
ALTER TABLE activities ADD COLUMN IF NOT EXISTS completion_photo_at timestamptz;
ALTER TABLE activities ADD COLUMN IF NOT EXISTS completion_photo_place text NOT NULL DEFAULT '';
ALTER TABLE activities ADD COLUMN IF NOT EXISTS completion_photo_lat double precision;
ALTER TABLE activities ADD COLUMN IF NOT EXISTS completion_photo_lng double precision;
ALTER TABLE activities ADD COLUMN IF NOT EXISTS completion_photo_by text NOT NULL DEFAULT '';
ALTER TABLE activities ADD COLUMN IF NOT EXISTS completion_trace_code text NOT NULL DEFAULT '';
ALTER TABLE activities ADD COLUMN IF NOT EXISTS completion_photo_sha256 text NOT NULL DEFAULT '';
CREATE TABLE IF NOT EXISTS completion_proofs (
  trace_code text PRIMARY KEY,
  activity_id text NOT NULL REFERENCES activities(id) ON DELETE CASCADE,
  leader_id text NOT NULL REFERENCES users(id),
  leader_name text NOT NULL DEFAULT '',
  activity_title text NOT NULL DEFAULT '',
  college_name text NOT NULL DEFAULT '',
  server_at timestamptz NOT NULL,
  expires_at timestamptz NOT NULL,
  lat double precision,
  lng double precision,
  place text NOT NULL DEFAULT '',
  geo_verified boolean NOT NULL DEFAULT false,
  geo_distance_m double precision,
  fence_name text NOT NULL DEFAULT '',
  photo_url text NOT NULL DEFAULT '',
  photo_sha256 text NOT NULL DEFAULT '',
  signature text NOT NULL DEFAULT '',
  sealed_at timestamptz
);
CREATE INDEX IF NOT EXISTS idx_completion_proofs_activity ON completion_proofs(activity_id, server_at DESC);
ALTER TABLE records ADD COLUMN IF NOT EXISTS evidence_images jsonb NOT NULL DEFAULT '[]'::jsonb;
ALTER TABLE cases ADD COLUMN IF NOT EXISTS evidence_images jsonb NOT NULL DEFAULT '[]'::jsonb;
CREATE TABLE IF NOT EXISTS evidence_uploads (
 url text PRIMARY KEY, student_id text NOT NULL REFERENCES users(id)
);
INSERT INTO evidence_uploads(url,student_id)
SELECT url,min(student_id) FROM (
 SELECT student_id,jsonb_array_elements_text(evidence_images) url FROM records WHERE jsonb_typeof(evidence_images)='array'
 UNION ALL SELECT r.student_id,jsonb_array_elements_text(c.evidence_images) FROM cases c JOIN records r ON r.id=c.record_id WHERE jsonb_typeof(c.evidence_images)='array'
) photos WHERE url LIKE '/api/v1/uploads/evidence/%' GROUP BY url HAVING count(DISTINCT student_id)=1
ON CONFLICT DO NOTHING;
ALTER TABLE activities ADD COLUMN IF NOT EXISTS audience_scope text NOT NULL DEFAULT 'all';
ALTER TABLE activities ADD COLUMN IF NOT EXISTS audience_targets jsonb NOT NULL DEFAULT '[]'::jsonb;
ALTER TABLE activities ADD COLUMN IF NOT EXISTS draft_accounts text[] NOT NULL DEFAULT '{}';
-- 旧版保存草稿时已占位。只转换未产生业务结果的草稿导入，保留相关快照以供核对。
CREATE TABLE IF NOT EXISTS draft_import_archive (
 enrollment_id text PRIMARY KEY, enrollment jsonb NOT NULL, record jsonb, history jsonb
);
INSERT INTO draft_import_archive
SELECT e.id,to_jsonb(e),to_jsonb(r),(SELECT jsonb_agg(h) FROM record_history h WHERE h.record_id=r.id)
FROM enrollments e JOIN activities a ON a.id=e.activity_id LEFT JOIN records r ON r.enrollment_id=e.id
WHERE a.status='draft' AND e.last_action='import' AND e.state='active'
AND (r.id IS NULL OR (r.status='active' AND r.current_decision_id IS NULL AND r.minutes=0 AND r.active_case_id IS NULL
AND NOT EXISTS(SELECT 1 FROM attendance_events x WHERE x.record_id=r.id)
AND NOT EXISTS(SELECT 1 FROM cases x WHERE x.record_id=r.id)
AND NOT EXISTS(SELECT 1 FROM decisions x WHERE x.record_id=r.id)))
ON CONFLICT DO NOTHING;
UPDATE activities a SET draft_accounts=ARRAY(SELECT DISTINCT k FROM unnest(a.draft_accounts || d.names) AS k ORDER BY k),version=version+1
FROM (SELECT e.activity_id,array_agg(u.account) names FROM enrollments e JOIN draft_import_archive ar ON ar.enrollment_id=e.id
JOIN users u ON u.id=e.student_id GROUP BY e.activity_id) d WHERE a.id=d.activity_id AND a.status='draft';
DELETE FROM enrollments e USING draft_import_archive ar,activities a
WHERE e.id=ar.enrollment_id AND a.id=e.activity_id AND a.status='draft' AND e.last_action='import';
-- 仅迁移内置演示管理员。ORG-PTU 是校级发布单位，不是学生所属学院。
INSERT INTO colleges(id,name)
 SELECT 'ORG-PTU','莆田学院' WHERE EXISTS (
 SELECT 1 FROM users WHERE id='U-ADMIN' AND account='admin' AND role='admin' AND is_demo AND college_id='COL-MGMT'
 ) AND NOT EXISTS (SELECT 1 FROM terms WHERE NOT is_demo) ON CONFLICT(id) DO NOTHING;
UPDATE users SET college_id='ORG-PTU',name='全校管理员'
 WHERE id='U-ADMIN' AND account='admin' AND role='admin' AND is_demo AND college_id='COL-MGMT'
 AND NOT EXISTS (SELECT 1 FROM terms WHERE NOT is_demo);
ALTER TABLE users ADD COLUMN IF NOT EXISTS student_no text NOT NULL DEFAULT '';
ALTER TABLE users ADD COLUMN IF NOT EXISTS major text NOT NULL DEFAULT '';
ALTER TABLE users ADD COLUMN IF NOT EXISTS grade text NOT NULL DEFAULT '';
ALTER TABLE users ADD COLUMN IF NOT EXISTS study_type text NOT NULL DEFAULT '';
CREATE TABLE IF NOT EXISTS student_registry (
 student_no text PRIMARY KEY, name text NOT NULL, college_id text NOT NULL REFERENCES colleges(id),
 major text NOT NULL, class_name text NOT NULL, activation_hash text NOT NULL
);
ALTER TABLE users ADD COLUMN IF NOT EXISTS registry_verified boolean NOT NULL DEFAULT false;
CREATE OR REPLACE VIEW enabled_users AS SELECT u.* FROM users u WHERE
 NOT EXISTS(SELECT 1 FROM terms WHERE NOT is_demo)
 OR (NOT u.is_demo AND (u.role<>'student' OR u.student_no='' OR u.registry_verified));
CREATE UNIQUE INDEX IF NOT EXISTS users_student_no_uq ON users(student_no) WHERE student_no <> '';
CREATE TABLE IF NOT EXISTS student_id_mappings (
  dept_code text NOT NULL,
  major_code text NOT NULL DEFAULT '',
  college_id text NOT NULL REFERENCES colleges(id),
  major_name text NOT NULL DEFAULT '',
  PRIMARY KEY (dept_code, major_code)
);
ALTER TABLE code_rounds ADD COLUMN IF NOT EXISTS method text NOT NULL DEFAULT 'code';
ALTER TABLE code_rounds ADD COLUMN IF NOT EXISTS qr_token text NOT NULL DEFAULT '';
ALTER TABLE attendance_events ADD COLUMN IF NOT EXISTS lat double precision;
ALTER TABLE attendance_events ADD COLUMN IF NOT EXISTS lng double precision;
ALTER TABLE attendance_events ADD COLUMN IF NOT EXISTS accuracy_m double precision;
ALTER TABLE attendance_events ADD COLUMN IF NOT EXISTS distance_m double precision;
ALTER TABLE attendance_events ADD COLUMN IF NOT EXISTS geo_status text NOT NULL DEFAULT '';
ALTER TABLE attendance_events ADD COLUMN IF NOT EXISTS device_id text NOT NULL DEFAULT '';
-- 多围栏快照：成功考勤事件保存当时命中的围栏信息；旧记录缺快照时按兼容口径读取，不伪造。
ALTER TABLE attendance_events ADD COLUMN IF NOT EXISTS fence_id text NOT NULL DEFAULT '';
ALTER TABLE attendance_events ADD COLUMN IF NOT EXISTS fence_name text NOT NULL DEFAULT '';
ALTER TABLE attendance_events ADD COLUMN IF NOT EXISTS radius_m int;
ALTER TABLE attendance_events ADD COLUMN IF NOT EXISTS tolerance_m double precision;
ALTER TABLE geo_rejections ADD COLUMN IF NOT EXISTS fence_id text NOT NULL DEFAULT '';
ALTER TABLE geo_rejections ADD COLUMN IF NOT EXISTS fence_name text NOT NULL DEFAULT '';
-- 存量单点活动（geo_lat/geo_lng 非空且尚无围栏）回填恰好一条围栏：
-- 名称取 place，空则“活动场地”；ID 稳定（F-<活动ID>-01），重复启动/迁移不重复插、不丢旧点、半径不漂移。
INSERT INTO activity_fences(id,activity_id,name,lat,lng,radius_m,sort_order)
SELECT 'F-'||a.id||'-01', a.id, COALESCE(NULLIF(btrim(a.place),''),'活动场地'), a.geo_lat, a.geo_lng, a.geo_radius_m, 0
FROM activities a
WHERE a.geo_lat IS NOT NULL AND a.geo_lng IS NOT NULL
  AND NOT EXISTS (SELECT 1 FROM activity_fences f WHERE f.activity_id=a.id)
ON CONFLICT (id) DO NOTHING;
`

// NTime 是可为空的 timestamptz 扫描目标。
type NTime struct {
	pgtype.Timestamptz
}

func (n NTime) Ptr() *time.Time {
	if !n.Valid {
		return nil
	}
	t := n.Time
	return &t
}

func (n NTime) Str(loc *time.Location) *string {
	if !n.Valid {
		return nil
	}
	s := FormatTime(n.Time, loc)
	return &s
}

// DBTX 抽象 *pgxpool.Pool 与 pgx.Tx 的公共查询能力。
type DBTX interface {
	Exec(ctx context.Context, sql string, arguments ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// ensureSchema 执行幂等建表。
func ensureSchema(ctx context.Context, db DBTX) error {
	if _, err := db.Exec(ctx, schemaSQL); err != nil {
		return fmt.Errorf("migrate schema: %w", err)
	}
	if _, err := db.Exec(ctx, demoNumbersSQL); err != nil {
		return fmt.Errorf("demo student numbers: %w", err)
	}
	return nil
}
