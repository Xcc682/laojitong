// 仅在 qa/start.ps1 的全新独立验收库运行，自动添加 50 个模拟账号。
// 2026-12-25 迁移：发布必须带报名区间与带队学生；报名走“申请待审 → 本场带队学生审核通过”真实链路；
// 末席并发改为“多份申请并发审批只成功一人”；跨活动并发审批验证最终时间冲突；相邻时段允许。
import { execFileSync } from 'node:child_process'
import assert from 'node:assert/strict'
const db = process.argv[2]
assert.match(db || '', /^laoji_qa_\d{14}$/)
const sql = (query) =>
  execFileSync(
    '.tools/pgsql/bin/psql.exe',
    ['-w', '-X', '-tA', '-h', '127.0.0.1', '-p', '55432', '-U', 'laoji', '-d', db, '-v', 'ON_ERROR_STOP=1', '-f', '-'],
    { encoding: 'utf8', input: query, env: { ...process.env, PGPASSWORD: 'laoji_local', PGCLIENTENCODING: 'UTF8' } },
  ).trim()
sql(`BEGIN;
INSERT INTO users(id,account,name,role,college_id,class_id,password_hash)
SELECT 'LAB-'||i,'lab'||i,'并发样本'||i,'student',college_id,class_id,password_hash FROM users,generate_series(1,50) i WHERE account='stu1' ON CONFLICT DO NOTHING;
INSERT INTO students_term(term_id,student_id)
SELECT term_id,'LAB-'||i FROM students_term,generate_series(1,50) i WHERE student_id='U-STU1' ON CONFLICT DO NOTHING;COMMIT;`)
const API = 'http://127.0.0.1:' + (process.env.QA_PORT || '19276') + '/api/v1'
const api = async (token, path, body, method = body ? 'POST' : 'GET', key = crypto.randomUUID()) => {
  const r = await fetch(API + path, {
    method,
    headers: { 'Content-Type': 'application/json', 'Idempotency-Key': key, ...(token ? { Authorization: 'Bearer ' + token } : {}) },
    body: body ? JSON.stringify(body) : undefined,
  })
  const d = await r.text()
  let value
  try {
    value = JSON.parse(d)
  } catch {
    value = d
  }
  return { status: r.status, data: value, ok: r.ok }
}
const ok = async (p) => {
  const r = await p
  assert.ok(r.ok, JSON.stringify(r.data).slice(0, 260))
  return r.data
}
const login = async (account) => (await ok(api('', '/sessions', { account, password: 'demo123' }))).token
const [host, audit, other, leadA, leadB, leadC] = await Promise.all(['host', 'audit', 'host2', 's05', 's06', 'c05'].map(login))
const states = (t) => ok(api(t, '/state'))
const accounts = await Promise.all(Array.from({ length: 50 }, (_, i) => login('lab' + (i + 1))))
const base = new Date()
base.setDate(base.getDate() + 1)
base.setHours(6 + 2 * Number(sql("SELECT count(*) FROM activities WHERE title LIKE '%并发'")), 0, 0, 0)
const stamp = (n) => new Date(+base + n * 60000).toISOString()
const signupOpen = new Date(Date.now() - 60000).toISOString()
const seed = Date.now().toString().slice(-6)
async function create(label, start, end, capacity, leader) {
  const title = '验收' + seed + label
  await ok(
    api(host, '/activities', {
      title,
      task: '整理图书',
      place: '南楼',
      campus: '紫霄校区',
      standard: '清点归还',
      notes: '',
      capacity,
      publish: true,
      signup_start: signupOpen,
      deadline: stamp(start - 5),
      start_at: stamp(start),
      end_at: stamp(end),
      leader_accounts: [leader],
      geo_lat: 25.5118,
      geo_lng: 119.04833,
      geo_radius_m: 150,
    }),
  )
  return (await states(host)).activities.find((a) => a.title === title)
}
const apply = (t, a, active = true, key) => api(t, '/activities/' + a.id + '/enrollment', { active }, 'PUT', key)
const approve = (leaderToken, a, e, approveFlag = true, key) =>
  api(leaderToken, '/activities/' + a.id + '/applications/' + e.id, { approve: approveFlag, version: e.version }, 'POST', key)
const activeCount = (id) => sql("SELECT count(*) FROM enrollments WHERE activity_id='" + id + "' AND state='active'")
const recordCount = (id) => sql("SELECT count(*) FROM records WHERE activity_id='" + id + "'")

// ---------- T04：50 份申请并发提交 → 不占名额；并发审批只成功一人 ----------
const a = await create('并发', 0, 60, 1, 's05')
const responses = await Promise.all(accounts.map((t) => apply(t, a)))
const accepted = responses.filter((r) => r.ok)
console.log('T04 申请阶段', accepted.length, '份待审提交成功，失败码', Array.from(new Set(responses.filter((r) => !r.ok).map((r) => r.data.code))))
assert.equal(accepted.length, 50, '容量 1 的活动仍应接收全部待审申请（pending 不占名额）')
assert.ok(accepted.every((r) => r.data.enrollment_state === 'pending' && r.data.joined === false && r.data.count === 0))
assert.equal(activeCount(a.id), '0')
assert.equal(recordCount(a.id), '0')
assert.equal(sql("SELECT count(*) FROM enrollments WHERE activity_id='" + a.id + "' AND state='pending'"), '50')
assert.equal((await states(leadA)).activities.find((x) => x.id === a.id).pending_count, 50, '带队人应看到 pending_count=50')
const approvals = await Promise.all(
  responses.map((r) => approve(leadA, a, r.data, true, crypto.randomUUID())),
)
const okApprovals = approvals.filter((r) => r.ok)
const failApprovals = approvals.filter((r) => !r.ok)
assert.equal(okApprovals.length, 1, '最后 1 个名额并发审批只能成功 1 人: ' + JSON.stringify(failApprovals.map((r) => r.data.code)))
assert.equal(failApprovals.length, 49)
assert.ok(failApprovals.every((r) => r.status === 409 && r.data.code === 'FULL'), '其余审批应返回 409 FULL: ' + JSON.stringify(Array.from(new Set(failApprovals.map((r) => r.status + ' ' + r.data.code)))))
assert.equal(activeCount(a.id), '1')
assert.equal(recordCount(a.id), '1', '只产生一条正式劳动记录，不超额')
const winIdx = approvals.findIndex((r) => r.ok)
const winner = accounts[winIdx]
const winnerE = responses[winIdx].data
const winnerApprove = okApprovals[0].data
assert.equal(winnerApprove.enrollment_state, 'active')
assert.ok(winnerApprove.record_id)
assert.equal((await states(leadA)).activities.find((x) => x.id === a.id).count, 1)
console.log('T04 并发审批仅 1 人成功，其余 49 人 409 FULL，正式人数 1、记录 1')

// ---------- T03/T06：通过幂等键撤回不重复占位；取消释放名额；同键/不同键重试不重复 ----------
const st0 = await states(winner)
const curA = st0.activities.find((x) => x.id === a.id)
const cancelKey = crypto.randomUUID()
const c1 = await ok(api(winner, '/activities/' + a.id + '/enrollment', { active: false, expected_state: 'active', version: curA.enrollment_version }, 'PUT', cancelKey))
assert.equal(c1.enrollment_state, 'left')
assert.equal(c1.enrollment_action, 'cancel')
assert.equal(c1.count, 0)
const c2 = await ok(api(winner, '/activities/' + a.id + '/enrollment', { active: false, expected_state: 'active', version: curA.enrollment_version }, 'PUT', cancelKey))
assert.equal(c2.enrollment_state, 'left')
assert.equal(activeCount(a.id), '0')
assert.equal(recordCount(a.id), '0', '取消报名应删除原记录并释放名额')
const joinKey = crypto.randomUUID()
const r1 = await ok(apply(winner, a, true, joinKey))
assert.equal(r1.enrollment_state, 'pending')
assert.equal(r1.joined, false)
const r2 = await ok(apply(winner, a, true, joinKey))
assert.equal(r2.id, r1.id, '同键重试复用同一申请行')
const r3 = await ok(apply(winner, a, true, crypto.randomUUID()))
assert.equal(r3.already, true, '不同键重复申请应返回 already 且不新增待审项')
assert.equal(r3.enrollment_state, 'pending')
assert.equal(sql("SELECT count(*) FROM enrollments WHERE activity_id='" + a.id + "' AND student_id=(SELECT id FROM users WHERE account='lab" + (winIdx + 1) + "')"), '1')
assert.equal(recordCount(a.id), '0')
const reApprove = await ok(approve(leadA, a, r1, true, crypto.randomUUID()))
assert.equal(reApprove.enrollment_state, 'active')
assert.equal(reApprove.count, 1)
assert.equal(activeCount(a.id), '1')
assert.equal(recordCount(a.id), '1')
const staleApprove = await approve(leadA, a, r1, true, crypto.randomUUID())
assert.equal(staleApprove.status, 409)
assert.equal(staleApprove.data.code, 'STALE_VERSION', '旧版本重放审批必须被拒绝')
assert.equal(activeCount(a.id), '1')
assert.equal(recordCount(a.id), '1')
console.log('T03/T06 撤回/取消幂等，同键重放不重复占位，旧版本审批被拒，重新通过后仅 1 条正式记录')

// ---------- T05：相邻时段允许；交叠拦截；同人同时审批两场最多成功一场 ----------
const b = await create('相邻', 60, 100, 2, 's06')
const c = await create('交叠', 45, 75, 2, 'c05')
const wb = await ok(apply(winner, b))
assert.equal(wb.enrollment_state, 'pending')
await ok(approve(leadB, b, wb))
const wc = await apply(winner, c)
assert.equal(wc.status, 409)
assert.equal(wc.data.code, 'TIME_CONFLICT', '与已有 active 报名交叠应被拦截')
assert.ok([a.id, b.id].includes(wc.data.conflict?.activity_id), '冲突对象应为已通过的 a 或 b: ' + JSON.stringify(wc.data.conflict))
assert.ok(wc.data.conflict?.overlap_start && wc.data.conflict?.overlap_end)
assert.equal(activeCount(c.id), '0')
const loser = accounts.find((t) => t !== winner)
const loserAccount = 'lab' + (accounts.indexOf(loser) + 1)
const [lb, lc] = await Promise.all([apply(loser, b), apply(loser, c)])
assert.equal(lb.status, 200)
assert.equal(lc.status, 200)
assert.equal(lb.data.enrollment_state, 'pending')
assert.equal(lc.data.enrollment_state, 'pending')
const race = await Promise.all([approve(leadB, b, lb.data), approve(leadC, c, lc.data)])
assert.equal(race.filter((r) => r.ok).length, 1, '同人两场交叠活动并发审批最多成功一场: ' + JSON.stringify(race.map((r) => r.status + ' ' + r.data.code)))
const raceFail = race.find((r) => !r.ok)
assert.equal(raceFail.status, 409)
assert.equal(raceFail.data.code, 'TIME_CONFLICT')
const winnerId = sql("SELECT id FROM users WHERE account='" + loserAccount + "'")
assert.equal(sql("SELECT count(*) FROM enrollments WHERE student_id='" + winnerId + "' AND activity_id IN ('" + b.id + "','" + c.id + "') AND state='active'"), '1')
assert.equal(sql("SELECT count(*) FROM records WHERE student_id='" + winnerId + "' AND activity_id IN ('" + b.id + "','" + c.id + "')"), '1', '冲突失败的活动不得产生记录')
assert.ok((await states(winner)).activities.find((x) => x.id === c.id).joined === false, 'winner 未通过 c，joined 应为 false')
console.log('T05 相邻时段 b 通过、c 交叠拦截；同人并发审批两场交叠活动仅 1 场成功且无多余记录')

// ---------- T23：跨院隔离、权限、导出 ----------
for (const token of [winner, host]) assert.equal((await api(token, '/reports/terms')).status, 403)
assert.ok(!(await states(other)).activities.some((x) => x.id === a.id))
assert.ok(!(await states(loser)).records.some((r) => r.activity_id === a.id))
const cross = await api(other, '/activities/' + a.id + '/actions', { action: 'cancel', version: a.version, reason: '其他学院' })
assert.ok([403, 404].includes(cross.status))
console.log('T23 跨院与学生记录隔离，导出权限正确')
const stats = await ok(api(audit, '/reports/terms'))
const roster = (await states(audit)).students
assert.ok(roster.some((s) => s.id === 'LAB-50' && s.minutes === 0))
assert.equal(stats.trim().split(/\r?\n/).slice(1).reduce((n, r) => n + Number(r.split(',')[7]), 0), roster.length)
console.log('T21 名册包含无认定记录学生')
const student = (await states(winner)).user
assert.equal(sql("SELECT count(*) FROM enrollments WHERE student_id='" + student.id + "' AND activity_id='" + a.id + "'"), '1')

// ---------- T06：撤销活动：待审失效、正式报名取消、记录清理、学生端可回读 ----------
const fresh = (await states(host)).activities.find((x) => x.id === a.id)
const pendingBefore = fresh.pending_count
assert.ok(pendingBefore >= 1, '撤销前应仍有待审申请用于验证失效口径')
await ok(api(host, '/activities/' + a.id + '/actions', { action: 'cancel', version: fresh.version, reason: '验收撤销' }))
const wins = await states(winner)
const wa = wins.activities.find((x) => x.id === a.id)
assert.equal(wa.status, 'cancelled')
assert.equal(wa.enrollment_state, 'cancelled')
assert.equal(wa.enrollment_action, 'release')
assert.equal(wa.count, 0)
assert.equal(activeCount(a.id), '0')
assert.equal(recordCount(a.id), '0', '撤销活动后原正式记录应清理')
assert.equal(sql("SELECT count(*) FROM enrollments WHERE activity_id='" + a.id + "' AND state='cancelled'"), String(50), '剩余 49 份待审 + 正式报名应转为 cancelled/release')
assert.equal(sql("SELECT count(*) FROM enrollments WHERE activity_id='" + a.id + "' AND state='pending'"), '0')
assert.equal((await states(leadA)).activities.find((x) => x.id === a.id).pending_count, 0)
console.log('T06 撤销在学生端可回读；待审统一失效、正式报名取消、记录清理，pending_count=0')
