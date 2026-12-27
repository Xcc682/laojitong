// 只连接隔离的本地验收库。用模拟定位、视频轨道和真实动态轮次检查两条扫码入口。
import { chromium } from '../web/node_modules/playwright/index.mjs'
import QRCode from '../web/node_modules/qrcode/lib/index.js'
import assert from 'node:assert/strict'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
const quick=process.argv.includes('--quick')
const root='http://127.0.0.1:19292'
const base='/activities/A-LIVE1'
const dist=fileURLToPath(new URL('../mini/dist/build/h5/', import.meta.url))
async function api(path,token,data,method=data?'POST':'GET'){
  const res=await fetch(root+'/api/v1'+path,{method,headers:{'Content-Type':'application/json','Idempotency-Key':crypto.randomUUID(),Authorization:'Bearer '+token},body:JSON.stringify(data)})
  const body=await res.json()
  assert.ok(res.ok,path+' '+body.message)
  return body
}
const sign=async account=>(await api('/sessions','',{account,password:'demo123'})).token
const host=await sign('host')
const activity=async()=>(await api('/state',host)).activities.find(a=>a.id==='A-LIVE1')
const browser=await chromium.launch({channel:'chrome'})
try{
 const a=await activity()
 if(a.attendance_mode!=='qr')await api(base,host,{version:a.version,attendance_mode:'qr'},'PATCH')
 for(const direct of [false,true]){
  const token=await sign('stu1')
  const p=await browser.newPage({viewport:{width:390,height:844}})
  p.setDefaultTimeout(7000)
  const errors=[],events=[]
  p.on('pageerror',e=>errors.push(e.message))
  await p.route('**/h5/**',r=>r.fulfill({path:path.join(dist,new URL(r.request().url()).pathname.slice(4)||'index.html')}))
  const submission=quick && !direct ? '/attendance/submit' : base+'/attendance'
  let released=false
  if(!direct)await p.route('**/api/v1/state',async r=>{
    if(events.includes(submission)){
      await new Promise(resolve=>setTimeout(resolve,1600))
      released=true
    }
    await r.continue()
  })
  p.on('request',r=>{
   if(!r.url().includes('/api/v1/'))return
   const url=r.url().split('/api/v1')[1]
   if(url.startsWith('/attendance') || url.includes('/state') || url.endsWith('/attendance'))events.push(url)
   if(url.endsWith('/attendance') || url==='/attendance/submit'){
    const body=r.postDataJSON()
    if(Object.keys(body).sort().join(',')!=='challenge,sealed')errors.push('unexpected fields')
   }
  })
  await p.addInitScript(t=>{
    localStorage.setItem('ljt-token',t)
    window.geoCalls=0
    window.receipts=[]
    new MutationObserver(changes=>{
      for(const change of changes)for(const node of change.addedNodes){
        if(node.nodeType===1 && (node.matches('.receiptSheet,.pendingResult') || node.querySelector('.receiptSheet,.pendingResult')))window.receipts.push(node.innerText)
      }
    }).observe(document,{subtree:true,childList:true})
    navigator.geolocation.getCurrentPosition=ok=>{
      window.geoCalls++
      setTimeout(()=>ok({coords:{latitude:25.512381,longitude:119.050475,accuracy:12}}),900)
    }
  },token)
  try{
   await p.goto(root+'/h5/#/pages/attendance?'+(direct || quick?'from=nav':'id=A-LIVE1'))
   if(direct){
     await p.locator('.elapsedValue').waitFor()
     assert.equal(await p.evaluate(()=>window.geoCalls),0)
     assert.equal(await p.locator('.checkOutAction').innerText(),'扫码签退')
     for (const [width,height] of [[320,568],[390,844]]){
       await p.setViewportSize({width,height})
       await p.waitForTimeout(300)
       await p.screenshot({path:'output/review-20261227/clock-'+width+'.png'})
     }
   }else {
     if(quick)await p.locator('.modeSegBtn').last().click()
     await p.locator('.submitAttendance').waitFor()
   }
   const qr=await api(base+'/rounds',host,{})
   const url=await QRCode.toDataURL(qr.qr_payload,{width:480,margin:4})
   await p.evaluate(async url=>{
     const img=new Image()
     img.src=url
     await img.decode()
     navigator.mediaDevices.getUserMedia=async()=>{
       window.geoAtCamera=window.geoCalls
       const c=document.createElement('canvas')
       c.width=c.height=480
       const stream=c.captureStream(12)
       const timer=setInterval(()=>stream.getVideoTracks()[0].readyState==='ended'?clearInterval(timer):c.getContext('2d').drawImage(img,0,0,480,480),85)
       return stream
     }
   },url)
   await p.locator(direct?'.checkOutAction':'.submitAttendance').click()
   await p.locator(direct?'.receiptTitle':'.elapsedValue').waitFor()
   if(direct){
     const receipt=p.locator('.receiptSheet')
     assert.match(await receipt.innerText(),/签退成功/)
     assert.doesNotMatch(await receipt.innerText(),/定位|距中心|误差|已同步|等待同步|现场记录/)
     assert.equal(await p.locator('.mapLayer').count(),0)
     for(const [width,height] of [[320,568],[390,844]]){
       await p.setViewportSize({width,height})
       const box=await receipt.boundingBox()
       const mask=await p.locator('.receiptMask').boundingBox()
       assert(Math.abs(box.y+box.height/2-mask.y-mask.height/2)<2 && Math.abs(box.x+box.width/2-width/2)<2)
       await p.screenshot({path:'output/campus-1227/receipt-'+width+'.png'})
     }
   }
   if(!direct){
     assert.equal(released,false,'计时不应等待状态回读')
     await p.waitForTimeout(1900)
     assert.deepEqual(await p.evaluate(()=>window.receipts),[])
     assert(await p.locator('.checkOutAction').evaluate(b=>b.hasAttribute('disabled')))
     const stamp=await p.locator('.elapsedValue').innerText()
     await p.waitForFunction(s=>document.querySelector('.elapsedValue')?.textContent!==s,stamp)
   }
   const calls=await p.evaluate(()=>[window.geoAtCamera,window.geoCalls])
   assert.deepEqual(calls,[1,1])
   assert.deepEqual(errors,[])
   const idx=events.indexOf('/attendance/challenge')
   assert(idx>=0)
   assert.equal(events[idx+1],submission)
   const rec=(await api('/state',token)).records.find(x=>x.activity_id==='A-LIVE1')
   assert.ok(rec.in_at && (!direct || rec.out_at))
   console.log('PASS',direct?'direct checkout':quick?'quick check-in':'activity check-in',calls,events)
  }catch(e){
    console.log(errors,events,(await p.locator('body').innerText()).slice(0,240))
    throw e
  }finally{await p.close()}
  if(!direct)await api(base+'/actions',host,{action:'switch_out',version:(await activity()).version})
 }
}finally{await browser.close()}
