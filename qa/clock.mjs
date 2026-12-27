// 用本地登录态模拟活动进度，不提交考勤。
import { chromium } from '../web/node_modules/playwright/index.mjs'
import assert from 'node:assert/strict'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
const base='http://127.0.0.1:19292'
const dist=fileURLToPath(new URL('../mini/dist/build/h5/',import.meta.url))
const browser=await chromium.launch({channel:'chrome'})
const page=await browser.newPage({viewport:{width:390,height:844},timezoneId:'Asia/Shanghai'})
page.setDefaultTimeout(9000)
const errors=[]
page.on('pageerror',e=>errors.push(e.message))
let headers
try{
  const {token}=await (await page.request.post(base+'/api/v1/sessions',{data:{account:'stu1',password:'demo123'}})).json()
  headers={Authorization:'Bearer '+token}
  const state=await (await page.request.get(base+'/api/v1/state',{headers})).json()
  const id='A-LIVE1'
  const a=state.activities.find(x=>x.id===id)
  const start=Date.parse('2026-12-27T14:00:00+08:00')
  const time=min=>new Date(start+min*60000).toISOString()
  Object.assign(a,{status:'in',joined:true,leading:false,attendance_mode:'code',start_at:time(0),end_at:time(60)})
  const rec=state.records.find(r=>r.activity_id===id)
  Object.assign(rec,{status:'active',in_at:time(0),out_at:null})
  const begin=Date.now()
  let elapsed=38
  await page.route('**/h5/**',r=>r.fulfill({path:path.join(dist,new URL(r.request().url()).pathname.slice(4)||'index.html')}))
  await page.route('**/api/v1/state',r=>r.fulfill({json:{...state,server_time:time(elapsed+(Date.now()-begin)/60000)}}))
  await page.addInitScript(t=>{
    localStorage.setItem('ljt-token',t)
    window.fixes=[]
    navigator.geolocation.getCurrentPosition=(ok,fail,opts)=>{
      window.fixes.push(opts.enableHighAccuracy)
      ok({coords:{latitude:25.5117,longitude:119.0481,accuracy:window.fixes.length===1?190:9}})
    }
  },token)
  await page.goto(base+'/h5/#/pages/attendance?from=nav')
  const btn=page.locator('.checkOutAction')
  assert.equal(await btn.innerText(),'等待开放签退')
  assert.match(await page.locator('.elapsedValue').innerText(),/^00:38:/)
  for(const [width,height] of [[320,568],[390,844]]){
    await page.setViewportSize({width,height})
    await page.waitForTimeout(250)
    const b=await btn.boundingBox()
    assert(b.y+b.height<=height-72,JSON.stringify(b))
    await page.screenshot({path:'output/review-20261227/mid-'+width+'.png'})
  }
  a.status='out'
  await page.getByText('输入签退码',{exact:true}).first().waitFor()
  assert.deepEqual(await page.evaluate(()=>window.fixes),[])
  await btn.click()
  await page.locator('.clockBack').waitFor()
  await page.waitForFunction(()=>window.fixes.length>=2)
  assert.deepEqual(await page.evaluate(()=>window.fixes),[false,true])
  await page.screenshot({path:'output/review-20261227/manual.png'})
  await page.locator('.clockBack').click()
  assert.match(await page.locator('.elapsedValue').innerText(),/^00:38:/)
  a.attendance_mode='qr'
  for(const [minute,stage] of [[1,0],[18,1],[38,2],[54,3],[65,3]]){
    elapsed=minute
    await page.reload()
    await page.locator('.plant.growth'+stage).waitFor()
    await page.waitForFunction(()=>[...document.querySelectorAll('.garden img')].length>=2 && [...document.querySelectorAll('.garden img')].every(i=>i.naturalWidth>0))
    assert.deepEqual(await page.evaluate(()=>window.fixes),[])
    assert.equal(await btn.innerText(),'扫码签退')
    if (minute>60) {
      assert.equal(await page.locator('.signedMark').innerText(),'活动已结束')
      assert.equal(await page.locator('.elapsedValue').innerText(),'01:00:00')
      assert.equal(await page.locator('.graceMoment').count(),0)
      const b=await btn.boundingBox()
      assert(b && b.y+b.height<=844-72,JSON.stringify(b))
    }
    await page.screenshot({path:'output/review-20261227/growth-'+minute+'.png'})
  }
  assert.deepEqual(errors,[])
  console.log('PASS timer, leader switch, accuracy fallback, return to clock')
}finally{
  if(headers)await page.request.delete(base+'/api/v1/sessions/current',{headers}).catch(()=>{})
  await browser.close()
}
