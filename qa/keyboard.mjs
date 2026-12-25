// 两种引擎只读验证。延迟首个读取，跨过 4.5 秒轮询周期。
import {chromium,webkit} from '../web/node_modules/playwright/index.mjs'
import assert from 'node:assert/strict'
const port=process.env.QA_PORT
assert.match(port,/^192(7[6-9]|80)$/)
const api='http://127.0.0.1:'+port+'/api/v1'
const H5=process.env.LJT_MINI_URL||'http://127.0.0.1:5187'
for(const engine of [chromium,webkit]){
 const b=await engine.launch(engine===chromium?{channel:'chrome'}:{})
 const p=await b.newPage({viewport:{width:320,height:568},reducedMotion:'reduce'})
 const errors=[]
 p.on('pageerror',e=>errors.push(e.message))
 const press=k=>p.keyboard.press(k)
 const focus=async sel=>{const l=p.locator(sel).first();await l.waitFor();await l.focus();await focused(sel)}
 const focused=sel=>p.waitForFunction(s=>document.activeElement.matches(s),sel,{timeout:2500})
 const shot=async n=>{await p.waitForTimeout(250);await p.screenshot({path:'output/playwright/recovery/'+engine.name()+'-'+n+'.png'})}
 let states=0,sessions=0
 p.setDefaultTimeout(9300)
 try{
   await p.route('**/api/v1/**',async r=>{
     const url=r.request().url().replace(/^.*\/api\/v1/,api)
     if(url.endsWith('/sessions'))sessions++
     if(url.endsWith('/state') && ++states===1)await new Promise(done=>setTimeout(done,5200))
     await r.fulfill({response:await r.fetch({url})})
   })
   await p.goto(H5)
   await p.locator('.account').first().waitFor()
   await press('Tab'); await focused('.account')
   await press('Tab');await press('Space')
   await p.locator('.account.chosen').filter({hasText:'学生乙'}).waitFor()
   await press('Tab');await focused('.loginBtn');await press('Enter')
   await p.locator('.act').first().waitFor()
   assert.equal(sessions,1)
   assert.equal(states,1,'慢速读取尚未完成，不应触发新一轮抢占')
   await focus('.chip');await press('Tab');await press('Enter')
   assert.equal(await p.locator('.chip.on').innerText(),'可报名')
   await focus('.dockItem:last-child');await press('Space')
   await p.locator('.idRow').waitFor()
   assert.match(await p.locator('.summaryMinutes').innerText(),/375/)
   await focus('.idRow');await press('Enter')
   await p.locator('.schoolInfo,.switchBtn.btn').first().waitFor()
   await focus('.switchBtn.btn');await press('Enter')
   await focused('.sheetBtnGhost')
   await press('Tab');await focused('.sheetBtnDanger')
   await press('Tab');await focused('.sheetBtnGhost')
   await press('Shift+Tab');await focused('.sheetBtnDanger')
   await press('Shift+Tab');await focused('.sheetBtnGhost')
   // 焦点不在按钮上时，Shift+Tab 应从最后一个按钮反向进入，而不是跳到危险确认。
   await p.locator('.sheetTitle').click()
   await press('Shift+Tab');await focused('.sheetBtnGhost')
   await shot('dialog')
   await p.setViewportSize({width:568,height:320})
   await p.evaluate(()=>{
     for(const node of document.querySelectorAll('.sheetPanel *')){
       const size=parseFloat(getComputedStyle(node).fontSize)
       node.style.fontSize=size*1.35+'px'
     }
   })
   await shot('landscape')
   assert.ok(await p.locator('.sheetPanel').evaluate(e=>e.getBoundingClientRect().bottom<=innerHeight && e.scrollWidth<=e.clientWidth+1))
   assert.ok(await p.locator('.sheetBtnGhost').evaluate(e=>{
     const box=e.getBoundingClientRect(),panel=e.closest('.sheetPanel').getBoundingClientRect()
     return box.bottom<=panel.bottom && box.top>=panel.top && box.height>=44
   }),'横屏取消按钮应完整露出')
   await press('Escape');await focused('.switchBtn.btn')
   await press('Enter');await focused('.sheetBtnGhost');await press('Space')
   await focused('.switchBtn.btn')
   assert.equal(await p.locator('.sheetMask').count(),0)
   // 弹层打开时返回上一页：弹层必须随页面关闭，不能残留到上一页执行退出。
   await press('Enter');await focused('.sheetBtnGhost')
   await p.goBack()
   await p.locator('.idRow').waitFor()
   await p.waitForTimeout(300)
   assert.equal(await p.locator('.sheetMask').count(),0,'返回上一页后弹层应关闭')
   assert.equal(await p.locator('.sheetBtnDanger').count(),0)
   await p.setViewportSize({width:320,height:568})
   assert.deepEqual(errors,[])
   console.log(engine.name(),'慢网、登录、筛选、导航、个人页、退出弹窗焦点循环、横屏放大、取消归位与返回关层通过')
 }catch(e){
   console.log(await p.evaluate(()=>[document.activeElement.outerHTML.slice(0,180),document.body.innerText.slice(-200)]),errors)
   await shot('keyboard-failed')
   throw e
 }finally{await b.close()}
}
