// 学生端 H5 搜索反馈回归：输入停顿期间显示「正在搜索…」加载态，随后结果淡入；
// 搜索框不再放「清除」按钮（直接删空输入即可恢复）；筛选切换也会触发结果进场动画。
// 用法：QA_PORT=19276 node qa/search-feedback.mjs（独立 QA 库；H5 默认取 LJT_MINI_URL 或 5187）
import assert from 'node:assert/strict'
import { chromium } from '../web/node_modules/playwright/index.mjs'

const API = 'http://127.0.0.1:' + (process.env.QA_PORT || '19276') + '/api/v1'
const H5 = process.env.LJT_MINI_URL || 'http://127.0.0.1:5187'
async function routeApi(p) {
  await p.route('**/api/v1/**', async (route) => {
    const response = await route.fetch({ url: route.request().url().replace(/^.*\/api\/v1/, API) })
    await route.fulfill({ response })
  })
}

const browser = await chromium.launch({ channel: 'chrome' })
const errors = []
const p = await browser.newPage({ viewport: { width: 390, height: 844 }, hasTouch: true, deviceScaleFactor: 1 })
p.setDefaultTimeout(8000)
p.on('pageerror', (e) => errors.push(e.message))
await routeApi(p)
async function checkHome() {
  await p.locator('.act').first().waitFor()
  const boxes = await p.evaluate(() => ['.hero','.search','.chips','.resultList .act'].map(selector => {
    const {x,y,width,height} = document.querySelector(selector).getBoundingClientRect()
    return {x,y,width,height}
  }))
  for (const [i,box] of boxes.entries()) {
    assert.ok(box.x >= 0 && box.width > 300 && box.x + box.width <= 390, '首页内容横向溢出')
    if (i) assert.ok(box.y >= boxes[i-1].y + boxes[i-1].height - 1, '活动列表应在筛选下方')
  }
  assert.equal(await p.locator('.homeLoader,.home.loading').count(),0)
}
try {
  let release
  const firstRead = new Promise(resolve => { release = resolve })
  await p.route('**/api/v1/state',async route=>{
    await firstRead
    await route.continue()
  },{times:1})
  await p.addInitScript(() => (sessionStorage.signedOut = '1'))
  await p.goto(H5)
  await p.getByText('进入劳纪通', { exact: true }).click()
  try {
    await p.locator('.homeLoader').waitFor()
    assert.equal(await p.locator('.home').count(),0,'加载页与正文不能共享横向布局')
  } finally { release() }
  await checkHome()
  await p.locator('.act').first().tap()
  await p.locator('.dTitle').waitFor()
  await p.goBack()
  await checkHome()
  await p.waitForTimeout(500)

  const total = await p.locator('.resultList .act').count()
  assert.ok(total >= 5, '首页活动列表应已加载')

  const input = p.locator('.search input')
  await input.fill('校园')
  // 输入停顿窗口内：结果区替换为加载态，标题右侧显示搜索中；搜索框内没有清除按钮
  await p.locator('.searchState').waitFor({ state: 'visible', timeout: 250 })
  assert.equal(await p.locator('.searchStateText').innerText(), '正在搜索…')
  assert.equal(await p.locator('.heading .count').innerText(), '搜索中')
  assert.ok(await p.locator('.searchSpinner').evaluate((e) => getComputedStyle(e).animationName.startsWith('searchSpin')))
  assert.equal(await p.locator('.searchClear').count(), 0, '搜索框内不应再有清除按钮')
  await p.screenshot({ path: 'docs/screenshots/search-loading-390.png' })

  // 约 420ms 后结果淡入，列表只保留匹配项
  await p.locator('.searchState').waitFor({ state: 'detached', timeout: 1200 })
  const titles = await p.locator('.resultList .act').allInnerTexts()
  assert.ok(titles.length === 3 && titles.every((t) => t.includes('校园')), '搜索结果应全部匹配「校园」: ' + titles.length)
  const anim = await p.locator('.resultList .act').first().evaluate((e) => getComputedStyle(e).animationName)
  assert.ok(['resultInA', 'resultInB'].includes(anim.split('-')[0]), '结果应有进场动画: ' + anim)
  assert.equal(await p.locator('.heading .count').innerText(), '3 场')
  await p.waitForTimeout(300)
  await p.screenshot({ path: 'docs/screenshots/search-results-390.png' })

  // 连续输入只保留最后一次结果，不会短暂闪出中间结果
  await input.fill('')
  await p.waitForTimeout(500)
  await input.pressSequentially('图书', { delay: 60 })
  await p.locator('.searchState').waitFor({ state: 'visible' })
  await p.locator('.searchState').waitFor({ state: 'detached', timeout: 1500 })
  const libTitles = await p.locator('.resultList .act').allInnerTexts()
  assert.ok(libTitles.length >= 1 && libTitles.every((t) => /图书|图书馆/.test(t)), '连续输入后结果应为「图书」匹配项')

  // 直接删空输入：恢复全部活动
  await input.fill('')
  await p.locator('.resultList .act').first().waitFor()
  await p.waitForFunction((n) => document.querySelectorAll('.resultList .act').length === n, total)

  // 无结果空态与「清除筛选」
  await input.fill('不存在的活动')
  await p.locator('.searchState').waitFor({ state: 'detached', timeout: 1500 })
  await p.locator('.resultList .empty').waitFor()
  assert.ok((await p.locator('.resultList .empty').innerText()).includes('没有符合条件的活动'))
  await p.locator('.resultList .empty .textBtn').tap()
  await p.locator('.resultList .empty').waitFor({ state: 'detached' })
  await p.waitForFunction((n) => document.querySelectorAll('.resultList .act').length === n, total)
  await p.waitForFunction(() => document.querySelector('.search input')?.value === '')

  // 筛选切换：结果重新进场
  await p.locator('.chip').nth(1).tap()
  await p.waitForTimeout(60)
  const chipAnim = await p.locator('.resultList .act').first().evaluate((e) => getComputedStyle(e).animationName)
  assert.ok(['resultInA', 'resultInB'].includes(chipAnim.split('-')[0]), '筛选切换后结果应有进场动画: ' + chipAnim)
  await p.waitForTimeout(350)
  const filtered = await p.locator('.resultList .act').count()
  assert.ok(filtered > 0 && filtered <= total)

  // 减少动态效果：关闭旋转与进场动画
  const reduce = await browser.newPage({ viewport: { width: 390, height: 844 }, hasTouch: true, reducedMotion: 'reduce' })
  reduce.setDefaultTimeout(8000)
  reduce.on('pageerror', (e) => errors.push(e.message))
  await reduce.addInitScript(() => (sessionStorage.signedOut = '1'))
  await routeApi(reduce)
  await reduce.goto(H5)
  await reduce.getByText('进入劳纪通', { exact: true }).click()
  await reduce.locator('.act').first().waitFor()
  await reduce.locator('.search input').fill('校园')
  const spin = await reduce.locator('.searchSpinner').evaluate((e) => getComputedStyle(e).animationName)
  assert.equal(spin, 'none')
  await reduce.close()

  assert.deepEqual(errors, [], '页面不应有运行时错误')
  console.log('OK 搜索加载态、无清除按钮、结果进场与减少动态效果通过；匹配', titles.length, '场；', '筛选', filtered, '场')
} finally {
  await browser.close()
}
