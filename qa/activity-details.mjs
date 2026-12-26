import { chromium } from '../web/node_modules/playwright/index.mjs'
import assert from 'node:assert/strict'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
const base='http://127.0.0.1:19292'
const dist=fileURLToPath(new URL('../mini/dist/build/h5/',import.meta.url))
const browser=await chromium.launch({channel:'chrome'})
const page=await browser.newPage({viewport:{width:390,height:844},timezoneId:'Asia/Shanghai'})
page.setDefaultTimeout(6000)
const errors=[]
page.on('pageerror',e=>errors.push(e.message))
let headers
try{
  const {token}=await (await page.request.post(base+'/api/v1/sessions',{data:{account:'c28',password:'demo123'}})).json()
  headers={Authorization:'Bearer '+token}
  const state=await (await page.request.get(base+'/api/v1/state',{headers})).json()
  await page.route('**/h5/**',r=>r.fulfill({path:path.join(dist,new URL(r.request().url()).pathname.slice(4)||'index.html')}))
  await page.addInitScript(t=>localStorage.setItem('ljt-token',t),token)
  if(process.env.QA_LEADER){
    await page.goto(base+'/h5/#/pages/hours')
    const bill=page.locator('.billRow').filter({hasText:'带队 · 渭庄社区清扫'})
    assert.match(await bill.innerText(),/47/)
    await bill.click()
    await page.getByText('带队时长',{exact:true}).first().waitFor()
    assert.equal(await page.locator('.evCard').count(),0)
    assert(!/未签到|未签退|申请补签/.test(await page.locator('body').innerText()))
    await page.screenshot({path:'output/review-20261227/leader.png'})
    console.log('PASS 47 minutes in leader bill and detail, no missed attendance')
  }
  const a=state.activities.find(a=>a.id==='A-101')
  Object.assign(a,{title:'图书馆志愿引导',college_name:'校图书馆',owner_name:'创建账号',publisher_name:'陈老师',status:'published',enrollment_state:'',leading:false,joined:false,has_leader:true,count:11,capacity:30,task:'引导读者入馆，协助整理书架。',standard:'',notes:'',cover_url:'/static/ptu-campus-hero.jpg',campus:'紫霄中区',place:'李文正图书馆',start_at:'2026-12-29T14:00:00+08:00',end_at:'2026-12-29T15:00:00+08:00',signup_start:'2026-12-24T09:00:00+08:00',deadline:'2026-12-28T18:00:00+08:00'})
  state.records=[]
  state.server_time='2026-12-26T08:30:00+08:00'
  await page.route('**/api/v1/state',r=>r.fulfill({json:state}))
  for(const width of [390,320,430]){
    if(width===320)a.title='图书馆志愿引导与阅读空间秩序维护志愿服务活动'
    await page.setViewportSize({width,height:width===320?568:844})
    await page.goto(base+'/h5/?qa='+width+'#/pages/detail?id=A-101')
    await page.locator('.enrollBtn').waitFor()
    await page.waitForTimeout(350)
    assert.equal(await page.locator('.publisher').innerText(),'发布人 陈老师')
    assert.deepEqual(await page.locator('.factLabel').allInnerTexts(),['活动时间','报名时间'])
    assert.equal(await page.locator('.signupText').textContent(),'12月24日 09:00–12月28日 18:00')
    assert(await page.locator('.detailSheet,.signupText,.activityTime,.dTitle').evaluateAll(nodes=>nodes.every(n=>n.scrollWidth<=n.clientWidth+1)))
    assert.match(await page.locator('.seatCount').innerText(),/剩余\s*19\s*席/)
    assert.equal(await page.locator('.enrollBtn').evaluate(n=>getComputedStyle(n).backgroundColor),'rgb(15, 93, 70)')
    const [left,right]=await Promise.all(['.seatCount','.enrollBtn'].map(sel=>page.locator(sel).boundingBox()))
    assert(left.x+left.width<=right.x && right.width>=width*0.45 && right.x+right.width<=width)
    assert(Math.abs(await page.locator('.seatFill').evaluate(n=>parseFloat(n.style.width))-100*11/30)<0.01)
    await page.screenshot({path:'output/review-20261227/detail-'+width+'.png'})
  }
  assert.deepEqual(errors,[])
  console.log('PASS panoramic cover, cross-day signup, long title, publisher, 19 seats and green action')
}finally{
  if(headers)await page.request.delete(base+'/api/v1/sessions/current',{headers}).catch(()=>{})
  await browser.close()
}
