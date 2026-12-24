// 把微信开发者工具模拟器停在指定页面（供文档截图用）。
// 用法：node qa/wechat-open.mjs home | detail | record
import auto from '../web/node_modules/miniprogram-automator/out/index.js'
const target = process.argv[2] || 'detail'
const api = process.env.MP_API || 'http://127.0.0.1:18080/api/v1'
const wait = (ms) => new Promise((r) => setTimeout(r, ms))
const mp = await auto.connect({ wsEndpoint: 'ws://127.0.0.1:9426' })
const route = () => mp.evaluate(() => getCurrentPages().map((p) => p.route).join(','))
try {
  if (target === 'detail' || target === 'record') {
    await mp.evaluate(() => {
      wx.reLaunch({ url: '/pages/login' })
    })
    await wait(900)
    if ((await route()) === 'pages/login') {
      await mp.evaluate(() => {
        const p = getCurrentPages().pop()
        const o = p.data.d.find((x) => x.g === 'stu2' || String(x.b).includes('学生乙'))
        p[o.i]({ type: 'tap' })
      })
      await wait(350)
      await mp.evaluate(() => {
        const p = getCurrentPages().pop()
        p[p.data.n]({ type: 'tap' })
      })
      await wait(3200)
    }
  }
  if (target === 'detail') {
    await mp.evaluate(() => {
      wx.reLaunch({ url: '/pages/detail?id=A-101' })
    })
    await wait(2600)
  } else if (target === 'record') {
    const s = await (
      await fetch(api + '/sessions', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ account: 'stu2', password: 'demo123' }),
      })
    ).json()
    const st = await (await fetch(api + '/state', { headers: { Authorization: 'Bearer ' + s.token } })).json()
    const rec = st.records.find((r) => r.status === 'exception')
    await mp.evaluate((u) => {
      wx.reLaunch({ url: u })
    }, '/pages/record?id=' + encodeURIComponent(rec.id))
    await wait(2600)
  } else {
    await mp.evaluate(() => {
      wx.reLaunch({ url: '/pages/home' })
    })
    await wait(2400)
  }
  console.log('当前页面', await route())
} finally {
  mp.disconnect()
}
