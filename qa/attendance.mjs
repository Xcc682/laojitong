// 仅供带 A-LIVE1 的独立验收库：覆盖 6 位现场码签到 → 15 秒动态二维码签退的严格分离流程。
// Chrome 模拟相机与定位；现场码、轮次、考勤、方式切换与回执使用实际接口。
import { chromium } from '../web/node_modules/playwright/index.mjs'
import QRCode from '../web/node_modules/qrcode/lib/index.js'
import assert from 'node:assert/strict'
const port=process.env.QA_PORT || '19280'
assert.match(port,/^192(7[6-9]|80)$/)
const api='http://127.0.0.1:'+port+'/api/v1'
const H5=process.env.LJT_MINI_URL||'http://127.0.0.1:5187'
async function req(path,token,body,method=body?'POST':'GET'){
  const headers={'Content-Type':'application/json','Idempotency-Key':crypto.randomUUID()}
  if(token) headers.Authorization='Bearer '+token
  const r=await fetch(api+path,{headers,body:body?JSON.stringify(body):undefined,method})
  const d=await r.json()
  assert.ok(r.ok,path+' '+(d.message||r.status))
  return d
}
const sign=async account=>(await req('/sessions','',{account,password:'demo123'})).token
const host=await sign('admin')
const base='/activities/A-LIVE1'
const state=()=>req('/state',host)
const hostAct=async()=>(await state()).activities.find(a=>a.id==='A-LIVE1')
const setMode=async(mode)=>{const a=await hostAct();return req(base,host,{attendance_mode:mode,version:a.version},'PATCH')}
const b=await chromium.launch({channel:'chrome'})
const p=await b.newPage({viewport:{width:390,height:844},permissions:['geolocation'],geolocation:{latitude:25.44930,longitude:119.00430,accuracy:12}})
p.setDefaultTimeout(8000)
const errors=[],writes=[]
p.on('pageerror',e=>{errors.push(e.message);console.log(e.message)})
const shot=async name=>{await p.waitForTimeout(420);await p.screenshot({path:'output/playwright/mint-'+name+'.png'})}
const click=async t=>p.getByText(t,{exact:true}).filter({visible:true}).first().click()
const student=await sign('stu1')
const row=async()=>(await req('/state',student)).records.find(r=>r.activity_id==='A-LIVE1')
async function camera(payload){
 const url=await QRCode.toDataURL(payload,{width:480,margin:4})
 await p.evaluate(async url=>{
  const i=new Image();i.src=url;await i.decode()
  const c=document.createElement('canvas');c.width=c.height=480
  const draw=()=>c.getContext('2d').drawImage(i,0,0,480,480)
  draw()
  navigator.mediaDevices.getUserMedia=async()=>{
   const stream=c.captureStream(12)
   window.qaTrack=stream.getVideoTracks()[0]
   const timer=setInterval(()=>window.qaTrack.readyState==='ended'?clearInterval(timer):draw(),90)
   return stream
  }
 },url)
}
try{
 let cold=true
 await p.route('**/api/v1/**',async r=>{
   const url=r.request().url().replace(/^.*\/api\/v1/,api)
   if(url.endsWith('/attendance'))writes.push(r.request().postDataJSON().method)
   if(cold&&url.endsWith('/state')){cold=false;await new Promise(done=>setTimeout(done,950))}
   await r.fulfill({response:await r.fetch({url})})
 })
 await p.goto(H5)
 await shot('login')
 await click('进入劳纪通')
 await p.locator('.homeLoader').waitFor()
 await shot('loading')
 await p.locator('.dockItem').nth(1).click()
 // 现场码模式：只有 6 位输入卡片，没有扫码入口
 const input=p.locator('.codeEntry input')
 await input.waitFor()
 assert.equal(await p.locator('.scanAction').count(),0,'现场码模式不应出现扫码按钮')
 // P0D：地图自导航栏下沿铺满窗口；卡片在可用区域（导航栏下沿至底栏上沿）居中，按钮不被遮挡。
 for(const [width,height] of [[320,568],[430,932],[390,844]]){
   await p.setViewportSize({width,height})
   await p.waitForTimeout(280)
   const g=await p.evaluate(()=>{
     const root=[...document.querySelectorAll('.attendancePage.inputMode')].find(e=>e.offsetParent!==null)
     if(!root)return null
     const b=e=>{if(!e)return null;const r=e.getBoundingClientRect();return {x:r.x,y:r.y,w:r.width,h:r.height,bottom:r.bottom,right:r.right}}
     const dock=[...document.querySelectorAll('.glassDock')].map(e=>e.getBoundingClientRect()).find(b=>b.width>0&&b.top<innerHeight)
     return {page:b(root),map:b(root.querySelector('.mapLayer')),site:b(root.querySelector('.siteMap')),sheet:b(root.querySelector('.visitSheet')),submit:b(root.querySelector('.submitAttendance')),dockTop:dock?dock.top:null}
   })
   assert.ok(g&&g.map&&g.site&&g.sheet&&g.submit,'未找到签到页几何 '+width)
   assert.ok(Math.abs(g.map.x)<1 && Math.abs(g.map.w-width)<1 && Math.abs(g.map.y-44)<1 && Math.abs(g.map.bottom-height)<1,'签到地图未铺满 '+width+': '+JSON.stringify(g.map))
   assert.ok(Math.abs(g.site.x-g.map.x)<1 && Math.abs(g.site.y-g.map.y)<1 && Math.abs(g.site.w-g.map.w)<1 && Math.abs(g.site.bottom-g.map.bottom)<1,'地图底图与 mapLayer 不一致 '+width)
   const bottom=g.dockTop??g.map.bottom
   const center=(g.map.y+bottom)/2
   assert.ok(Math.abs(g.sheet.y+g.sheet.h/2-center)<2,'卡片未在可用区域居中 '+width+': '+JSON.stringify({center:g.sheet.y+g.sheet.h/2,want:center}))
   assert.ok(Math.abs(g.sheet.x+g.sheet.w/2-width/2)<1 && g.sheet.y>g.map.y && g.sheet.bottom<=bottom+1,'卡片位置异常 '+width+': '+JSON.stringify(g.sheet)+' bottom='+bottom)
   assert.ok(Math.abs(g.submit.x+g.submit.w/2-width/2)<1 && g.submit.bottom<=g.sheet.bottom+1,'主按钮越出卡片 '+width)
 }
 await p.setViewportSize({width:390,height:844})
 await shot('code')
 await input.fill('012')
 assert.match(await p.locator('.digitsField').innerText(),/0\s*1\s*2/)
 await p.locator('.dockItem').nth(2).click()
 await p.locator('.idRow').waitFor()
 await shot('profile')
 await click('首页')
 await p.locator('.act').filter({hasText:'图书馆志愿引导'}).first().click()
 await p.locator('.actionbar .btn').waitFor()
 assert.equal(await p.locator('.side-btn').count(),0,'详情页只保留一种核验入口')
 assert.equal(await p.locator('.actionbar .btn').count(),1)
 await shot('detail')
 for(const w of [320,390,430]){
   await p.setViewportSize({width:w,height:844})
   const bb=await p.locator('.actionbar .btn').boundingBox()
   assert.ok(bb && bb.x>=0 && bb.x+bb.width<=w && Math.abs(bb.height-52)<1,'主按钮应适配宽度 '+w)
 }
 await p.setViewportSize({width:390,height:844})
 await click('输入现场码')
 await input.waitFor()
 assert.equal(await input.inputValue(),'')
 await p.goBack(); await p.goBack()
 await p.locator('.dockItem').nth(1).click()
 await input.waitFor()
 const rnd=await req(base+'/rounds',host,{})
 assert.equal(rnd.method,'code'); assert.match(String(rnd.code),/^\d{6}$/); assert.ok(!('qr_payload' in rnd),'现场码模式不应下发二维码载荷')
 const pin=rnd.code
 await input.fill(pin==='000000'?'999999':'000000')
 await click('确认签到')
 await p.locator('.attendancePage .alert').waitFor()
 assert.ok(!(await row()).in_at)
 await input.fill(pin)
 await p.waitForTimeout(220)
 await click('确认签到')
 await p.locator('.geoPass').waitFor()
 await shot('receipt')
 assert.ok((await row()).in_at)
 // 等回执与刷新后的状态对账为已同步再离开；否则待确认记录会在下次进入时恢复旧回执而非空态。
 await p.getByText('已同步到「我的劳动」',{exact:true}).waitFor({timeout:9000})
 await click('完成')
 await p.getByText('校园活动',{exact:true}).waitFor({timeout:8000})
 // 发布者切换为动态二维码并进入签退阶段
 const cur=await hostAct()
 await req(base+'/actions',host,{action:'switch_out',version:cur.version})
 await setMode('qr')
 const modeAct=await hostAct()
 assert.equal(modeAct.attendance_mode,'qr')
 await p.locator('.dockItem').nth(1).click()
 await p.locator('.qrPanel .submitAttendance').waitFor()
 assert.equal(await p.locator('.codeEntry input').count(),0,'二维码模式不应出现 6 位输入框')
 await shot('attendance-qr')
 // 拒绝权限或主动取消时，不允许绕到手输，也不触发写入。
 await p.evaluate(()=>{navigator.mediaDevices.getUserMedia=async()=>{throw new DOMException('Permission denied','NotAllowedError')}})
 await p.locator('.qrPanel .submitAttendance').click()
 await p.locator('.qrPanel .inputAlert').filter({hasText:'相机'}).waitFor()
 assert.equal(await input.count(),0)
 await shot('camera-denied')
 await p.evaluate(()=>{navigator.mediaDevices.getUserMedia=async()=>{
   const stream=document.createElement('canvas').captureStream(5)
   window.cancelledTrack=stream.getVideoTracks()[0]
   return stream
 }})
 await p.locator('.qrPanel .submitAttendance').click()
 await p.locator('.scannerPreview video').waitFor()
 await click('取消扫码')
 assert.equal(await p.evaluate(()=>window.cancelledTrack.readyState),'ended')
 assert.deepEqual(writes,['manual','manual'])
 // 异场二维码被拦截且不写考勤
 await camera('ljt|qr|2|ANOTHER|out|RD-OTHER|AAAAAAAAAAAAAAAAAAAAAAAA')
 await p.locator('.qrPanel .submitAttendance').click()
 await p.getByText('你尚未报名该活动',{exact:true}).waitFor()
 assert.equal(await p.evaluate(()=>window.qaTrack.readyState),'ended')
 assert.deepEqual(writes,['manual','manual'])
 // 六位数字不可当成二维码，上一阶段载荷不可用于签退。
 for(const [value,msg] of [['123456','请扫描现场动态二维码'],['ljt|qr|2|A-LIVE1|in|RD-OLD|AAAAAAAAAAAAAAAAAAAAAAAA','二维码已刷新，请扫描当前场次二维码']]){
   await camera(value)
   await p.locator('.qrPanel .submitAttendance').click()
   await p.getByText(msg,{exact:true}).waitFor()
   assert.deepEqual(writes,['manual','manual'])
 }
 // 当前轮次动态二维码签退成功
 const qr=await req(base+'/rounds',host,{})
 assert.equal(qr.method,'qr'); assert.ok(!('code' in qr),'二维码模式不应下发 6 位现场码'); assert.match(qr.qr_payload,/^ljt\|qr\|2\|A-LIVE1\|out\|/)
 await camera(qr.qr_payload)
 await p.locator('.qrPanel .submitAttendance').click()
 await p.getByText('签退成功',{exact:true}).waitFor()
 await p.locator('.geoPass').waitFor()
 await shot('receipt-qr')
 assert.equal(await p.evaluate(()=>window.qaTrack.readyState),'ended')
 assert.ok((await row()).out_at)
 assert.deepEqual(writes,['manual','manual','scan'])
 // 等同步对账完成（清掉本地待确认记录）后再离开回执页。
 await p.getByText('已同步到「我的劳动」',{exact:true}).waitFor({timeout:9000})
 await click('完成')
 await p.getByText('校园活动',{exact:true}).waitFor({timeout:8000})
 // 切回现场码模式并确认不再展示扫码入口
 await setMode('code')
 await p.locator('.dockItem:visible').nth(1).click()
 await p.locator('.emptyState').waitFor()
 assert.equal(await p.locator('.emptyState .emptyTitle').innerText(),'暂无签到签退任务')
 assert.deepEqual(errors,[])
 console.log('通过：现场码单入口签到 → 发布者切二维码 → 异场拦截 → 动态二维码签退；方式严格分离、相机释放、服务端回读、无待签活动')
}catch(e){
 console.log(await p.locator('body').innerText(),writes)
 await shot('error')
 throw e
}finally{await b.close()}
