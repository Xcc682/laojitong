import { chromium } from '../web/node_modules/playwright/index.mjs'
import assert from 'node:assert/strict'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

const base = process.env.QA_URL || 'http://127.0.0.1:19292'
const local = base === 'http://127.0.0.1:19292'
assert(local || base === 'https://lj.xcxhy.xyz')
const dist = fileURLToPath(new URL('../mini/dist/build/h5/', import.meta.url))
const browser = await chromium.launch({ channel: 'chrome', headless: true })
const page = await browser.newPage({ timezoneId: 'Asia/Shanghai', viewport: { width: 375, height: 844 } })
page.setDefaultTimeout(6500)
const errors = []
page.on('pageerror', e => errors.push(e.message))
const api = page.request
let headers
try {
  if (local) await page.route('**/h5/**', r => r.fulfill({ path: path.join(dist, new URL(r.request().url()).pathname.slice(4) || 'index.html') }))
  await page.goto(base + '/h5/#/pages/login')
  await page.locator('.authTab').last().click()
  const inputs = page.locator('.flField input')
  await inputs.first().fill('202510803301')
  const pick = async (index, choice) => {
    await page.locator('.flSelect').nth(index).click()
    await page.locator('.optRow').filter({ hasText: choice }).first().click()
  }
  await pick(0,'计算机与大数据学院')
  await pick(1,'软件工程')
  assert.match(await page.locator('.parsedRow').innerText(),/软工253/)
  await pick(0,'管理学院')
  assert.equal(await page.locator('.flSelect .flValue').last().innerText(),'')
  await pick(0,'计算机与大数据学院')
  await inputs.first().fill('202510804101')
  await pick(1,'数据科学与大数据技术')
  assert.match(await page.locator('.parsedRow').innerText(),/数据251/)
  assert.equal(await page.locator('.flSelect input').count(),0)
  await page.screenshot({path:'output/class-labels-20261227/register.png'})
  console.log('PASS dependent major picker, soft engineering 253, data 251')
  const login = await api.post(base + '/api/v1/sessions', { data: { account: 'stu1', password: 'demo123' } })
  const { token,user } = await login.json()
  headers = { Authorization: 'Bearer ' + token }
  assert.equal(user.class_name,'会计241')
  const state = await (await api.get(base+'/api/v1/state',{headers})).json()
  assert.equal(state.user.class_name,'会计241')
  const a = state.activities.find(a=>a.id==='A-101') || state.activities[0]
  if (local) {
    Object.assign(a,{start_at:'2026-12-27T00:29:00+08:00',end_at:'2026-12-27T00:59:00+08:00',signup_start:'2026-12-27T00:26:00+08:00',deadline:'2026-12-27T00:29:00+08:00'})
    await page.route('**/api/v1/state', r=>r.fulfill({json:state}))
  }
  await page.evaluate(t=>localStorage.setItem('ljt-token',t),token)
  await page.goto(base+'/h5/?qa=detail#/pages/detail?id='+a.id)
  const range=await page.locator('.activityTime').innerText(), signup=await page.locator('.signupText').innerText()
  assert.equal(await page.locator('.publisher').innerText(),'发布人 '+(a.publisher_name || a.owner_name))
  assert(!range.includes('周') && !signup.includes('周'))
  if(local) {
    for (const width of [320,375,430]) {
      await page.setViewportSize({width,height:820})
      assert.deepEqual(await page.locator('.factLabel').allInnerTexts(),['活动时间','报名时间'])
      const rows=await page.locator('.activityTime,.signupText').evaluateAll(nodes=>nodes.map(n=>[n.offsetHeight,n.scrollWidth<=n.clientWidth,n.offsetLeft]))
      assert(rows.every(([h,fit,x])=>h<=23 && fit && x===rows[0][2]),JSON.stringify({width,rows}))
    }
    assert.equal(range,'12月27日 00:29–00:59')
    assert.equal(signup,'12月27日 00:26–00:29')
  }
  console.log('PASS existing class, activity and registration times',range,signup)
  assert.deepEqual(errors,[])
} catch(e) {
  console.log(errors,(await page.locator('body').innerText()).slice(0,260))
  throw e
} finally {
  if (headers) await api.delete(base+'/api/v1/sessions/current',{headers}).catch(()=>{})
  await browser.close()
}
