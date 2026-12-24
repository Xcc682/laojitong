import { chromium } from '../web/node_modules/playwright/index.mjs'
import dayjs from '../web/node_modules/dayjs/dayjs.min.js'
const browser = await chromium.launch({ channel: 'chrome', headless: true })
try {
  for (const [width, height] of [
    [1440, 950],
    [1280, 768],
    [390, 844],
  ]) {
    const mini = width < 500
    const p = await browser.newPage({ viewport: { width, height } })
    p.on('pageerror', (e) => console.error('error', e.message))
    p.on('console', (e) => {
      if (['warning', 'error'].includes(e.type())) console.log(e.text().slice(0, 150))
    })
    const user = { name: '林知远', role: mini ? 'student' : 'host', id: '001' }
    const activities = [
      '校园花圃养护',
      '渭庄社区清扫',
      '图书馆书架整理',
      '操场清洁',
      '食堂志愿服务',
      '自行车整理',
      '图书馆整理',
    ].map((title, i) => {
      const d = dayjs().startOf('day').add(i, 'day').add(14, 'hour')
      return {
        title,
        id: 'a' + i,
        place: [
          '紫霄校区 · 生态园入口',
          '渭庄社区3号楼前',
          '图书馆二层',
          '主体育场',
          '紫霄第二食堂',
          '教学楼广场',
          '图书馆二层',
        ][i],
        campus: '紫霄校区',
        count: 10 + i * 3,
        capacity: 30,
        status: i ? 'published' : 'in',
        start_at: d.toISOString(),
        end_at: d.add(2, 'hour').toISOString(),
        deadline: d.toISOString(),
        joined: i === 0,
      }
    })
    const state = {
      user,
      activities,
      students: [{ ...user, minutes: 375, credit: 'below' }],
      records: [{ id: 'r', activity_id: 'a0', name: '郑云', status: 'exception', student_id: user.id }],
      server_time: dayjs().toISOString(),
    }
    await p.route('**/api/v1/**', (r) =>
      r.fulfill({ json: r.request().url().endsWith('sessions') ? { user, token: 'fixture' } : state }),
    )
    if (mini)
      await p.addInitScript(() => {
        localStorage.setItem('ljt-token', 'fixture')
      })
    await p.goto('http://127.0.0.1:' + (mini ? 5187 : 5186), { waitUntil: 'networkidle' })
    await p.waitForTimeout(600)
    console.log(width, (await p.locator('body').innerText()).slice(0, 140))
    await p.screenshot({ path: 'output/playwright/layout-' + width + '.png' })
    await p.close()
  }
} finally {
  await browser.close()
}
