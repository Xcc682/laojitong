import { chromium } from '../web/node_modules/playwright/index.mjs'
import path from 'node:path'
const b = await chromium.launch({ channel: 'chrome', headless: true })
const base = process.env.QA_URL
async function page(token, web = false) {
  const p = await b.newPage({
    viewport: web ? { width: 1440, height: 960 } : { width: 390, height: 844 },
    geolocation: { latitude: 25.5117, longitude: 119.0481, accuracy: 110 },
    permissions: ['geolocation'],
  })
  p.setDefaultTimeout(7500)
  p.on('pageerror', (e) => {
    failures++
    console.log('ERROR', e.message.slice(0, 150))
  })
  await p.route('**/*', async (r) => {
    const url = new URL(r.request().url())
    if (url.origin !== base) return r.abort()
    if (url.pathname.startsWith('/api/v1/')) return r.continue()
    let file = url.pathname.replace(/^\/h5\//, '/').slice(1) || 'index.html'
    await r
      .fulfill({
        path: path.resolve(
          '../../..',
          web ? 'web/dist' : 'mini/dist/build/h5',
          file,
        ),
      })
      .catch(() => r.abort())
  })
  await p.addInitScript(
    ({ token, web }) =>
      web
        ? sessionStorage.setItem('ljt', token)
        : localStorage.setItem('ljt-token', token),
    { token, web },
  )
  return p
}
const txt = async (p) =>
  (await p.locator('body').innerText()).replace(/\s+/g, ' ')
let failures = 0
function check(flag, msg) {
  if (!flag) throw Error(msg)
}
async function run(id, fn) {
  try {
    await fn()
    console.log('PASS', id)
  } catch (e) {
    failures++
    console.log(id, e.message.slice(0, 320))
  }
}
async function mini(url, token = process.env.QA_STUDENT) {
  const p = await page(token)
  await p.goto(base + '/h5/#/pages/' + url)
  return p
}
async function web(name) {
  const p = await page(process.env.QA_ADMIN, true)
  await p.goto(base + '/')
  await p.getByText('活动管理', { exact: true }).first().click()
  await p.getByPlaceholder('搜索活动或地点').fill(name)
  await p.getByText(name, { exact: true }).first().click()
  return p
}

try {
  await Promise.all([
    run('web logout', async () => {
      const p = await page(process.env.QA_HOST, true)
      await p.goto(base + '/')
      const done = p.waitForResponse(
        (r) => r.url().endsWith('/sessions/current') && r.status() === 200,
      )
      await p.locator('button[title="退出并切换账号"]').click()
      await done
    }),
    run('student logout', async () => {
      const p = await mini('profile', process.env.QA_EXTRA)
      const done = p.waitForResponse(
        (r) => r.url().endsWith('/sessions/current') && r.status() === 200,
      )
      await p.locator('.logoutBtn').click()
      await p.getByText('退出并切换', { exact: true }).last().click()
      await done
    }),
    run('admin evidence', async () => {
      const p = await page(process.env.QA_ADMIN, true)
      await p.goto(base + '/')
      await p.getByText('学期统计', { exact: true }).first().click()
      await p
        .locator('tr')
        .filter({ hasText: 'U-STU2' })
        .getByText('明细', { exact: true })
        .click()
      await p
        .locator('.todoLine')
        .filter({ hasText: process.env.QA_PHOTO })
        .click()
      await p.waitForFunction(() =>
        [...document.querySelectorAll('.el-image img')].some(
          (x) => x.src.startsWith('blob:') && x.naturalWidth > 0,
        ),
      )
      await p.locator('.el-image img').first().click()
      const viewer = p.locator('.el-image-viewer__img').first()
      await viewer.waitFor()
      await viewer.evaluate((img) => img.decode())
      check(
        (await viewer.getAttribute('src')) ===
          (await p.locator('.el-image img').first().getAttribute('src')),
        '预览与所选照片不一致',
      )
      await p.locator('.el-image-viewer__close').click()
      await viewer.waitFor({ state: 'hidden' })
    }),
    run('pending withdrawal', async () => {
      const p = await mini('detail?id=A-101', process.env.QA_FREE)
      await p.getByText('申请报名', { exact: true }).first().click()
      await p.getByText('撤回申请', { exact: true }).first().click()
      await p.getByText('重新申请', { exact: true }).waitFor()
    }),
    run('counts', async () => {
      const p = await mini('history?id=approved', process.env.QA_LEAD)
      await p.locator('.termPill').waitFor()
      await p.waitForFunction(
        () =>
          !document.querySelector('.histLoader') &&
          !!document.querySelector('.termPill') &&
          !document.querySelector('.termPill').innerText.includes('全部学期'),
      )
      check(
        !(await p.locator('.termPill').innerText()).includes('全部学期'),
        'term',
      )
      check(
        (await p.locator('.histTab.on').innerText()).includes('已完成'),
        'tab',
      )
      check(!(await txt(p)).includes('社区公益劳动（上学期）'), 'old record')
    }),
    run('student evidence', async () => {
      const p = await mini(
        'record?id=' + process.env.QA_PHOTO,
        process.env.QA_STU2,
      )
      await p.locator('.evThumb').first().waitFor()
      await p.waitForFunction(() =>
        [...document.querySelectorAll('.evThumb img')].some(
          (x) => x.naturalWidth > 0,
        ),
      )
    }),
    run('expired', async () => {
      const p = await web('检查已过期')
      const c = await p.locator('.el-drawer .commands').first().innerText()
      check(
        c.includes('关闭未开展场次') && !/开场签到|撤销活动|导入名单/.test(c),
        c,
      )
    }),
    run('draft', async () => {
      const p = await web('检查草稿名单')
      await p.getByText('编辑草稿', { exact: true }).first().click()
      await p.locator('.impChip').first().waitFor()
      check((await p.locator('.impChip').count()) === 2, 'draft')
    }),
    run('import', async () => {
      const p = await web('检查重复名单')
      await p.getByText('导入名单', { exact: true }).first().click()
      await p.locator('.impPane textarea').fill('stu2\ns01\nc10')
      await p.getByText('识别加入', { exact: true }).click()
      await p.locator('.impSubmitBar button').click()
      await p
        .locator('.el-message-box')
        .getByText('确认导入', { exact: true })
        .click()
      await p.locator('.impReport').waitFor()
      const c = await p.locator('.impReport').innerText()
      check(
        c.includes('2 / 2') &&
          c.includes('已在名单 1') &&
          c.includes('时间冲突 1'),
        c,
      )
    }),
    run('credit', async () => {
      const p = await page(process.env.QA_ADMIN, true)
      await p.goto(base + '/')
      await p.getByText('学期统计', { exact: true }).first().click()
      const row = p.locator('tr').filter({ hasText: 'U-STU2' })
      await row.getByText('认定学分', { exact: true }).waitFor()
    }),
    run('history', async () => {
      const p = await mini('history?id=all', process.env.QA_LEAD)
      const old = p.locator('.hRow').filter({ hasText: '社区公益劳动（上学期）' })
      const status = await old.innerText()
      check(status.includes('已完成') && !status.includes('480 分钟'), status)
      await old.click()
      await p.locator('.recHead').waitFor()
      const c = await txt(p)
      check(
        c.includes('480') && !/申请更正|申请补签|未找到/.test(c),
        c.slice(-200),
      )
    }),
    run('hours', async () => {
      const p = await mini('hours', process.env.QA_LEAD)
      await p.locator('.hoursEmpty').waitFor()
      const total = p.locator('.hoursDigits')
      const scoped = p.locator('.scopeDigits')
      check(await total.innerText() === '8' && await scoped.innerText() === '0', await txt(p))
      await p.locator('.hoursScope').click()
      await p.locator('.optRow:not(.on)').filter({ hasText: '学年' }).first().click()
      await p.locator('.billRow').waitFor()
      check(await total.innerText() === '8' && await scoped.innerText() === '8', await txt(p))
      await p.locator('.billRow').filter({ hasText: '480' }).first().click()
      await p.locator('.recHead').waitFor()
      check((await txt(p)).includes('480') && !(await txt(p)).includes('申请更正'), '往期详情')
    }),
    run('home and effective hours', async () => {
      const p = await mini('home')
      await p.locator('.heroDigits').waitFor()
      check(!(await txt(p)).includes('查看记录'), '首页仍有查看记录')
      await p.locator('.heroDigits').click()
      check(await p.locator('.heroDigits').isVisible(), '首页时长误触跳转')
      await p.locator('.dockItem').last().click()
      await p.getByText('参加历史', { exact: true }).waitFor()
      await p.getByText('学时明细', { exact: true }).click()
      await p.locator('.billRow').first().waitFor()
      const values = await p.locator('.billVal').allInnerTexts()
      check(values.sort().join() === '+102,+120', values.join())
      check(await p.locator('.scopeDigits').innerText() === '3.7', await txt(p))
      check((await p.locator('.billSub').innerText()).includes('222'), '明细合计')
      await p.locator('.hoursScope').click()
      await p.locator('.optRow').filter({ hasText: '全部学期' }).click()
      await p.locator('.hoursPicker').filter({ hasText: '全部学期' }).waitFor()
      check(await p.locator('.billRow').count() === 2, '未入账活动混入明细')
    }),
    run('missing checkout belongs in history', async () => {
      const p = await mini('hours', process.env.QA_MISSING_OUT)
      await p.locator('.hoursEmpty').waitFor()
      check(await p.locator('.billRow').count() === 0, '缺签退进入已计入明细')
      await p.goto(base + '/h5/#/pages/history?id=todo')
      await p.locator('.hRow').filter({ hasText: '未签退' }).click()
      await p.getByText('申请补签', { exact: true }).last().click()
      await p.getByText('提交补签申请', { exact: true }).waitFor()
    }),
    run('effective decision during correction', async () => {
      const p = await page(process.env.QA_STUDENT)
      await p.route('**/api/v1/my-history*', route => route.fulfill({ json: {
        terms: [{ id: 'cur', name: '2026-2027 学年第一学期', is_current: true }],
        items: ['submitted', 'exception', 'returned', 'rejected', 'ready', 'approved', 'verified'].map((record_status, i) => ({
          term_id: 'cur', record_id: 'r' + i, title: '活动' + i, record_status,
          has_effective: i === 0, minutes: 90,
        })),
      } }))
      await p.goto(base + '/h5/#/pages/hours')
      await p.locator('.billName').first().waitFor()
      check((await p.locator('.billName').allInnerTexts()).join() === '活动0', await txt(p))
      check(await p.locator('.hoursDigits').innerText() === '1.5', '更正待审保留原时长')
    }),
    run('approved', async () => {
      const p = await mini('record?id=' + process.env.QA_RID)
      await p.getByText('申请更正', { exact: true }).last().click()
      await p.getByText('提交更正申请', { exact: true }).waitFor()
    }),
    run('preEnroll', async () => {
      const p = await mini('detail?id=' + process.env.QA_FID)
      await p.getByText('检查尚未开放', { exact: true }).first().waitFor()
      const c = await txt(p)
      check(
        !/报名已截止|取消报名/.test(c) && c.includes('已报名'),
        c.slice(-200),
      )
    }),
    run('map', async () => {
      const p = await mini('fence-map?id=' + process.env.QA_AID)
      await p.getByText(/定位精度不足/).waitFor()
      await p
        .context()
        .setGeolocation({
          latitude: 25.5117,
          longitude: 119.0481,
          accuracy: 10,
        })
      await p.locator('.fmIconBtn').last().click()
      await p.getByText(/距边界/).waitFor()
      await p.locator('.fmChip').last().click()
      await p.getByText(/在范围内/).waitFor()
    }),
  ])
} finally {
  await b.close()
}
if (failures) process.exitCode = 1
