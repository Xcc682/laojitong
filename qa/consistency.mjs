// 仅在 qa/start.ps1 的全新独立验收库运行，自动添加 50 个模拟账号。
import { execFileSync } from 'node:child_process'
import assert from 'node:assert/strict'
const db = process.argv[2]
assert.match(db || '', /^laoji_qa_\d{14}$/)
const sql = (query) =>
  execFileSync(
    '.tools/pgsql/bin/psql.exe',
    [
      '-w',
      '-X',
      '-tA',
      '-h',
      '127.0.0.1',
      '-p',
      '55432',
      '-U',
      'laoji',
      '-d',
      db,
      '-v',
      'ON_ERROR_STOP=1',
      '-f',
      '-',
    ],
    { encoding: 'utf8', input:query, env: { ...process.env, PGPASSWORD: 'laoji_local', PGCLIENTENCODING: 'UTF8' } },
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
    headers: {
      'Content-Type': 'application/json',
      'Idempotency-Key': key,
      ...(token ? { Authorization: 'Bearer ' + token } : {}),
    },
    body: JSON.stringify(body),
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
  assert.ok(r.ok, JSON.stringify(r.data).slice(0, 220))
  return r.data
}
const login = async (account) => (await ok(api('', '/sessions', { account, password: 'demo123' }))).token
const [host, audit, other] = await Promise.all(['host', 'audit', 'host2'].map(login))
const states = (t) => ok(api(t, '/state'))
const accounts = await Promise.all(Array.from({ length: 50 }, (_, i) => login('lab' + (i + 1))))
const base = new Date()
base.setDate(base.getDate() + 1)
base.setHours(6 + 2 * Number(sql("SELECT count(*) FROM activities WHERE title LIKE '%并发'" )), 0, 0, 0)
const stamp = (n) => new Date(+base + n * 60000).toISOString()
const seed = Date.now().toString().slice(-6)
async function create(label, start, end, capacity = 2) {
  const title = '验收' + seed + label
  await ok(
    api(host, '/activities', {
      title,
      task: '整理图书',
      place: '南楼',
      campus: '紫霄',
      standard: '清点归还',
      notes: '',
      capacity,
      publish: true,
      start_at: stamp(start),
      end_at: stamp(end),
      deadline: stamp(start - 5),
      geo_lat: 25.5118,
      geo_lng: 119.04833,
      geo_radius_m: 150,
    }),
  )
  return (await states(host)).activities.find((a) => a.title === title)
}
const enroll = (t, a, active = true, key) =>
  api(t, '/activities/' + a.id + '/enrollment', { active }, 'PUT', key)
const a = await create('并发', 0, 60, 1)
const responses = await Promise.all(accounts.map((t) => enroll(t, a)))
const accepted = responses.filter((r) => r.ok)
console.log(
  'T04',
  accepted.length,
  '成功，失败码',
  Array.from(new Set(responses.filter((r) => !r.ok).map((r) => r.data.code))),
)
assert.equal(accepted.length, 1)
assert.equal(responses.filter((r) => r.status === 409).length, 49)
assert.equal(
  sql("SELECT count(*) FROM enrollments WHERE activity_id='" + a.id + "' AND state='active'"),
  '1',
)
const winner = accounts[responses.findIndex((r) => r.ok)]
const key = crypto.randomUUID()
await ok(enroll(winner, a, false, key))
await ok(enroll(winner, a, false, key))
const joinKey = crypto.randomUUID()
await ok(enroll(winner, a, true, joinKey))
await ok(enroll(winner, a, true, joinKey))
assert.equal((await states(host)).activities.find((x) => x.id === a.id).count, 1)
console.log('T03/T06 重试不重复占位')
const b = await create('相邻', 60, 100),
  c = await create('交叠', 45, 75)
await ok(enroll(winner, b))
assert.equal((await enroll(winner, c)).status, 409)
const loser = accounts.find((t) => t !== winner)
const race = await Promise.all([enroll(loser, b), enroll(loser, c)])
assert.equal(race.filter((r) => r.ok).length, 1)
console.log('T05 相邻可报，交叠拦截，同人并发只有一个成功')
for (const token of [winner, host]) assert.equal((await api(token, '/reports/terms')).status, 403)
assert.ok(!(await states(other)).activities.some((x) => x.id === a.id))
assert.ok(!(await states(loser)).records.some((r) => r.activity_id === a.id))
const cross = await api(other, '/activities/' + a.id + '/actions', {
  action: 'cancel',
  version: a.version,
  reason: '其他学院',
})
assert.ok([403, 404].includes(cross.status))
console.log('T23 跨院与学生记录隔离，导出权限正确')
const stats = await ok(api(audit, '/reports/terms'))
const roster=(await states(audit)).students
assert.ok(roster.some(s=>s.id==='LAB-50'&&s.minutes===0))
assert.equal(stats.trim().split(/\r?\n/).slice(1).reduce((n,r)=>n+Number(r.split(',')[7]),0),roster.length)
console.log('T21 名册包含无认定记录学生')
const student = (await states(winner)).user
assert.equal(
  sql(
    "SELECT count(*) FROM enrollments WHERE student_id='" + student.id + "' AND activity_id='" + a.id + "'",
  ),
  '1',
)
const fresh = (await states(host)).activities.find((x) => x.id === a.id)
await ok(
  api(host, '/activities/' + a.id + '/actions', {
    action: 'cancel',
    version: fresh.version,
    reason: '验收撤销',
  }),
)
assert.equal((await states(winner)).activities.find((x) => x.id === a.id)?.status, 'cancelled')
console.log('T06 撤销在学生端可回读')
