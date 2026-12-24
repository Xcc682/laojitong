// 微信开发者工具（游客模式，自动化端口 9426）编译产物运行期核对。
// 通过编译后的事件绑定调用登录 → 核对首页学时、活动详情、劳动记录三个页面实际渲染数据。
// 说明：这是工具内模拟器核对，不等于真机触屏、真机扫码或线上域名校验。
import auto from '../web/node_modules/miniprogram-automator/out/index.js'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
setTimeout(() => {
  console.error('wechat.mjs timeout')
  process.exit(2)
}, 45000).unref()
const api = process.env.MP_API || 'http://127.0.0.1:18080/api/v1'
const wait = (ms) => new Promise((r) => setTimeout(r, ms))
const mp = await auto.connect({ wsEndpoint: 'ws://127.0.0.1:9426' })
const route = () => mp.evaluate(() => getCurrentPages().map((p) => p.route))
const strings = () =>
  mp.evaluate(() => Object.values(getCurrentPages().pop().data).filter((v) => typeof v === 'string'))
const allText = () => mp.evaluate(() => JSON.stringify(getCurrentPages().pop().data))
const open = async (url, expected) => {
  await mp.evaluate((u) => {
    wx.reLaunch({ url: u })
  }, url)
  await wait(2300)
  assert.deepEqual(await route(), [expected], '未能进入 ' + expected)
}

try {
  // 用演示服当前种子取学生乙与一条缺签退记录，避免写死随机编号
  const [sess, state] = await (async () => {
    const s = await (
      await fetch(api + '/sessions', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ account: 'stu2', password: 'demo123' }),
      })
    ).json()
    const st = await (await fetch(api + '/state', { headers: { Authorization: 'Bearer ' + s.token } })).json()
    return [s, st]
  })()
  const rec = state.records.find((r) => r.status === 'exception')
  assert.ok(rec, '演示库缺少学生乙异常记录')
  assert.equal(state.students.find((x) => x.id === s2id(state, sess)).minutes, 375)
  // 种子日期相对启动日生成，按当前演示库动态取 A-101 的日期、星期与起止时刻
  const act = state.activities.find((a) => a.id === 'A-101')
  assert.ok(act, '演示库缺少 A-101')
  assert.equal(act.geo_radius_m, 150, 'A-101 应带 150 米定位围栏')
  assert.ok(!('geo_lat' in act) && !('geo_lng' in act), '学生端活动数据不应暴露精确场地坐标')
  const iso = act.start_at, isoEnd = act.end_at
  const dateLabel = Number(iso.slice(5, 7)) + '月' + Number(iso.slice(8, 10)) + '日'
  const weekLabel = '周' + '日一二三四五六'[new Date(Date.parse(iso)).getDay()]
  const startHM = iso.slice(11, 16), endHM = isoEnd.slice(11, 16)

  // 1) 登录页：选择“学生乙”，调用编译产物绑定的提交事件
  await mp.evaluate(() => wx.reLaunch({ url: '/pages/login' }))
  await wait(900)
  assert.deepEqual(await route(), ['pages/login'])
  const picked = await mp.evaluate(() => {
    const p = getCurrentPages().pop()
    const o = p.data.d.find((x) => x.g === 'stu2' || String(x.b).includes('学生乙'))
    p[o.i]({ type: 'tap' })
    return { label: o.b, submit: p.data.n }
  })
  await wait(350)
  assert.equal(
    await mp.evaluate(() => getCurrentPages().pop().data.d.find((x) => x.g === 'stu2').d),
    true,
    '学生乙未被选中',
  )
  await mp.evaluate(() => {
    const p = getCurrentPages().pop()
    p[p.data.n]({ type: 'tap' })
  })
  await wait(3200)
  assert.deepEqual(await route(), ['pages/home'])
  // 页面数据可能完整，但工具把旧脚本与新模板配对。核对实际事件绑定和屏幕位置。
  const template = readFileSync(new URL('../mini/dist/build/mp-weixin/pages/home.wxml', import.meta.url), 'utf8')
  const selectKey = template.match(/<floating-tabs\b[^>]*bindselect="{{(\w+)}}"/)?.[1]
  assert.ok(selectKey, '首页模板缺少底栏 select 绑定')
  assert.equal(await mp.evaluate(key => {
    const page = getCurrentPages().pop()
    return typeof page[page.data[key]]
  }, selectKey), 'function', '底栏绑定与当前脚本不匹配，请清除编译缓存后重新编译')
  const page = await mp.currentPage()
  const search = await page.$('.search')
  const card = await page.$('.act')
  const searchBox = await search.offset()
  const firstBox = await card.offset()
  const width = await mp.evaluate(() => wx.getWindowInfo().windowWidth)
  assert.ok(firstBox.top > searchBox.top && firstBox.left >= 0 &&
    firstBox.left + (await card.size()).width <= width + 1, '活动列表错位或超出手机屏幕')
  const hs = await strings()
  const homeState = hs.find((v) => /还差|达标/.test(v))
  const homeAll = await mp.evaluate(() => JSON.stringify(getCurrentPages().pop().data))
  assert.ok(homeState && homeState.includes('105'), '首页差额不正确: ' + homeState)
  assert.ok(homeAll.includes('/static/covers/'), '首页活动未带演示封面')
  console.log('小程序登录与首页', picked.label, homeState)

  // 2) 活动详情：时间、地点、名额与演示封面
  await open('/pages/detail?id=A-101', 'pages/detail')
  const ds = await strings()
  for (const want of ['渭庄社区清扫', dateLabel, weekLabel, startHM, endHM, '紫霄校区 · 渭庄3-4号学生社区楼下集合', '可报名', '/static/covers/cleanup.jpg'])
    assert.ok(ds.some((v) => v.includes(want)), '详情页缺少: ' + want)
  console.log('小程序详情页', ds.filter((v) => /月|:|渭庄|紫霄|可报名/.test(v)).slice(0, 9).join(' / '))

  // 3) 劳动记录：缺签退异常与申请核对入口
  // 开发者工具在连续 navigateTo 时偶发不跳转，记录页同样用 reLaunch 进入
  await open('/pages/record?id=' + encodeURIComponent(rec.id), 'pages/record')
  const rs = await strings()
  const all = await allText()
  for (const want of [rec.activity_title, '待核实', '申请核对', '缺签退', '未采集'])
    assert.ok(all.includes(want), '记录页缺少: ' + want)
  console.log('小程序劳动记录', rec.id, rs.filter((v) => /待核实|缺|申请|未采集|分钟/.test(v)).slice(0, 8).join(' / '))
  console.log('OK 微信开发者工具运行期核对通过（工具内模拟器，不等于真机）')
} finally {
  mp.disconnect()
}
function s2id(state, sess) {
  return sess.user.id
}
