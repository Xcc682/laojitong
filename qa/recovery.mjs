// 新验收库。拦截 H5 网络并核对真实考勤写入，定位和相机权限使用浏览器模拟。
import {chromium,webkit} from '../web/node_modules/playwright/index.mjs'
import assert from 'node:assert/strict'
const port=process.env.QA_PORT
assert.match(port,/^192(7[6-9]|80)$/)
const api='http://127.0.0.1:'+port+'/api/v1', act='/activities/A-LIVE1'
const H5 = process.env.LJT_MINI_URL || 'http://127.0.0.1:5187'
const engine=process.argv[2]||'chromium'
const baseline=process.argv.includes('--before')
const out='output/playwright/recovery/'+engine+(baseline?'-before':'')
async function call(path,token,body,method=body?'POST':'GET'){
 const res=await fetch(api+path,{method,headers:{'Content-Type':'application/json',Authorization:'Bearer '+token,'Idempotency-Key':crypto.randomUUID()},body:JSON.stringify(body)})
 const d=await res.json()
 assert.ok(res.ok,path+' '+(d.message||res.status))
 return d
}
const sign=async account=>(await call('/sessions','',{account,password:'demo123'})).token
const host=await sign('host'), stu=await sign('stu1')
const row=async()=>(await call('/state',stu)).records.find(r=>r.activity_id==='A-LIVE1')
const activity=async()=>(await call('/state',host)).activities.find(r=>r.id==='A-LIVE1')
assert.equal((await activity()).status,'in')
assert.ok(!(await row()).in_at)
const b=await (engine==='webkit'?webkit.launch():chromium.launch({channel:'chrome'}))
const context=await b.newContext({viewport:{width:320,height:568},hasTouch:true})
const p=await context.newPage()
p.setDefaultTimeout(9000)
const writes=[],errors=[],input=p.locator('.codeEntry input'),card=p.locator('.visitSheet')
p.on('pageerror',e=>errors.push(e.message))
let fail='',offline=false,accepted,blocked=0
const shot=async name=>{await p.waitForTimeout(280);await p.screenshot({path:out+'-'+name+'.png'})}
async function submit(){
 const round=await call(act+'/rounds',host,{})
 await input.fill(round.code)
 await p.locator('.submitAttendance').click()
}
try{
 await p.addInitScript(()=>{
   window.denied=true
   Object.defineProperty(navigator,'geolocation',{configurable:true,value:{getCurrentPosition(ok,err){
     if(window.denied)err({code:1,message:'User denied Geolocation'})
     else ok({coords:{latitude:25.4493,longitude:119.0043,accuracy:10}})
   }}})
 })
 await p.route('**/api/v1/**',async r=>{
   try{
     const url=r.request().url().replace(/^.*\/api\/v1/,api)
     if(url.endsWith('/state') && offline){blocked++;return await r.abort('failed')}
     if(url.endsWith('/attendance')){
       writes.push(r.request().postDataJSON().kind)
       offline=true
       if(fail==='before')return await r.abort('failed')
       const res=await r.fetch({url})
       accepted=await res.json()
       if(fail==='after')return await r.abort('failed')
       return await r.fulfill({response:res})
     }
     await r.fulfill({response:await r.fetch({url})})
   }catch(e){ if(!/Target closed|context disposed|Request context disposed|aborted/i.test(String(e?.message||e)))throw e }
 })
 await p.goto(H5)
 await p.getByText('进入劳纪通',{exact:true}).click()
 await p.locator('.dockItem').nth(1).click()
 await input.waitFor()
 if(!baseline){
   // 兼容旧链接时只打开页面。即使带有正确数字也必须经学生输入确认。
   const valid=await call(act+'/rounds',host,{})
   const nav=p.url()
   await p.evaluate(()=>window.denied=false)
   await p.goto(nav+'&id=A-LIVE1&scan='+valid.code+'&stage=in')
   await p.reload()
   await input.waitFor()
   assert.equal(await input.inputValue(),'')
   assert.equal(writes.length,0)
   await p.goto(nav)
   await p.reload()
   await input.waitFor()
 }
 await submit()
 await p.locator('.geoNotice').waitFor()
 console.log('拒绝定位',await p.locator('.geoNTitle').innerText(),await p.locator('.fixBadge').innerText())
 assert.equal(writes.length,0)
 await shot('denied')
 await p.evaluate(()=>window.denied=false)
 if(!baseline){
   // P0D：越界/拒绝面板的“重新定位”只刷新定位，不自动提交；恢复授权后保留现场码，再由用户确认提交。
   await p.locator('.geoBtnPrimary').click()
   await p.locator('.geoNotice').waitFor({state:'detached',timeout:8000})
   await input.waitFor()
   assert.equal(writes.length,0,'重新定位本身不得提交考勤')
   const entered=await input.inputValue()
   assert.match(entered,/^\d{6}$/,'重新定位后应保留已输入的现场码: '+entered)
   fail='before'
   await p.locator('.submitAttendance').click()
   await p.locator('.pendingResult').waitFor()
   assert.equal(await p.locator('.submitAttendance').count(),0)
   assert.ok(!(await row()).in_at)
   assert.ok(blocked>0)
   await shot('unconfirmed')
   offline=false
   await input.waitFor()
   await p.locator('.inputAlert').waitFor()
   assert.equal(await input.inputValue(),'')
   assert.equal(writes.length,1)
   await shot('retry')
 }
 if(baseline && !await input.isVisible())await p.locator('.geoNClose').click()
 fail='after'
 await submit()
 await p.locator(baseline?'.geoNotice.tone-lock':'.pendingResult').waitFor()
 const actual=await row()
 assert.ok(actual.in_at)
 assert.equal(accepted.server_at,actual.in_at)
 await shot('lost')
 if(!baseline){
   const data=await p.evaluate(()=>Object.entries(localStorage).find(([k])=>k.includes('attendance-pending:')))
   assert.ok(data?.[1] && !/accuracy|latitude|longitude|qr_payload|code|token/.test(data[1]))
   if(engine==='webkit'){
     // 重新打开同一链接仍然必须回读。切换到另一学生时不显示本账号结果。
     const other=await p.context().newPage()
     await other.route('**/api/v1/**',async r=>{
       const url=r.request().url().replace(/^.*\/api\/v1/,api)
       await r.fulfill({response:await r.fetch({url})})
     })
     await other.goto(H5+'/#/pages/login')
     await other.locator('.account').first().waitFor({timeout:9000})
     await other.getByText('学生乙',{exact:true}).click()
     await other.getByText('进入劳纪通',{exact:true}).click()
     await other.locator('.dockItem').nth(1).click()
     await other.locator('.emptyState').waitFor({timeout:5000})
     assert.equal(await other.locator('.geoPass,.pendingResult').count(),0)
     // uni-app H5 把首页映射为 #/；换号后旧页面必须离开待确认回执页。
     await p.waitForURL(/#\/$/,{timeout:9000})
     assert.equal(await p.locator('.geoPass,.pendingResult,.codeEntry').count(),0)
     await other.close()
     await p.goto(H5+'/#/pages/login')
     await p.getByText('学生甲',{exact:true}).click()
     offline=false
     await p.getByText('进入劳纪通',{exact:true}).click()
     await p.locator('.dockItem').nth(1).click()
   }
 }
 offline=false
 if(baseline){
   await p.waitForTimeout(5400)
   console.log('原版签到回读',actual.in_at,await card.innerText())
 }else{
   await p.locator('.passRecorded').waitFor()
   assert.match(await card.innerText(),/签到成功/)
   assert.ok((await card.innerText()).includes(actual.in_at.slice(11,19)))
   assert.deepEqual(writes,['in','in'])
 }
 await shot('restored')
 const a=await activity()
 await call(act+'/actions',host,{action:'switch_out',version:a.version})
 await p.reload()
 await input.waitFor()
 await p.evaluate(()=>window.denied=false)
 fail='ack'
 await submit()
 await p.locator('.receiptTitle').waitFor()
 const end=await row()
 assert.equal(end.out_at,accepted.server_at)
 await shot('ack')
 if(!baseline)assert.ok((await card.innerText()).includes(end.out_at.slice(11,19)))
 offline=false
 if(baseline){
   await p.waitForTimeout(5300)
   console.log('原版签退回读',end.out_at,await card.innerText())
 }else{
   await p.locator('.passRecorded').waitFor()
   assert.match(await card.innerText(),/签退成功/)
   assert.deepEqual(writes,['in','in','out'])
 }
 await shot('synced')
 assert.deepEqual(errors,[])
 console.log({engine,writes,blocked,record:actual.id,in_at:actual.in_at,out_at:end.out_at})
}catch(e){console.log('FAIL',e&&e.stack||e);console.log(await p.locator('body').innerText(),errors,writes,accepted?.message);await shot('failure');throw e}
finally{await b.close()}
