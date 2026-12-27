import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import path from 'node:path'
import { chromium } from '../web/node_modules/playwright/index.mjs'

// 只提供静态资源，让请求停在加载中，避免依赖实际接口的响应速度。
const mark = readFileSync('mini/src/static/mark.png')
const mp = 'mini/dist/build/mp-weixin'
assert.deepEqual(readFileSync(mp + '/static/mark.png'), mark)
assert.match(readFileSync(mp + '/common/assets.js', 'utf8'), /\/static\/mark\.png/)
assert.equal(readFileSync(mp + '/components/Sprout.wxml', 'utf8').match(/<image /g)?.length, 2)
const browser = await chromium.launch({ channel: 'chrome' })
const cases = [
  ['home', '/h5/', '.loaderTile', 76, 390],
  ['detail', '/h5/#/pages/detail?id=sample', '.loaderTile', 76, 320],
  ['login', '/h5/#/pages/login', '.inlineMark', 23, 390],
  ['admin', '/', '.bootMark', 54, 1024],
]
try {
  for (const [name, url, selector, size, width] of cases) {
    const page = await browser.newPage({ viewport: { width, height: 844 } })
    page.setDefaultTimeout(5000)
    const errors = []
    page.on('pageerror', e => errors.push(e.message))
    await page.addInitScript(name => {
      if (name === 'admin') sessionStorage.ljt = 'test'
      else if (name !== 'login') localStorage.setItem('ljt-token', 'test')
    }, name)
    await page.route('**/*', route => {
      const { pathname } = new URL(route.request().url())
      if (pathname.startsWith('/api/')) return
      const h5 = pathname.startsWith('/h5/')
      const dir = h5 ? 'mini/dist/build/h5' : 'web/dist'
      return route.fulfill({ path: path.join(dir, pathname.slice(h5 ? 4 : 1) || 'index.html') })
    })
    const image = page.waitForResponse(r => r.url().endsWith('/mark.png'))
    await page.goto('http://localhost' + url)
    if (name === 'login') {
      await page.locator('.flInput input').first().fill('sample')
      await page.locator('.flInput input').last().fill('sample')
      await page.locator('.loginBtn').first().click()
    }
    const icon = page.locator(selector).first()
    await icon.waitFor()
    assert.deepEqual(await (await image).body(), mark)
    await page.waitForFunction(s => {
      const el = document.querySelector(s)
      const img = el.querySelector('img') || el
      return img.naturalWidth > 0
    }, selector)
    const dims = await icon.evaluate(el => [el.offsetWidth, el.offsetHeight])
    assert.deepEqual(dims, [size, size])
    assert.deepEqual(errors, [])
    if (process.env.QA_OUTPUT) await page.screenshot({ path: path.join(process.env.QA_OUTPUT, name + '.png') })
    await page.close()
    console.log('PASS', name, size)
  }
} finally {
  await browser.close()
}
