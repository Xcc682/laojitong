// 隔离库、模拟前置摄像头，真实注册、检测和回读。绝不提交到生产。
import { chromium } from '../web/node_modules/playwright/index.mjs'
import assert from 'node:assert/strict'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
const root='http://127.0.0.1:19292'
const dist=fileURLToPath(new URL('../mini/dist/build/h5/',import.meta.url))
const b=await chromium.launch({channel:'chrome'})
const p=await b.newPage({viewport:{width:375,height:812}})
p.setDefaultTimeout(6000)
const errors=[]
p.on('pageerror',e=>errors.push(e.message))
try{
 await p.route('**/h5/**',r=>r.fulfill({path:path.join(dist,new URL(r.request().url()).pathname.slice(4)||'index.html')}))
 await p.addInitScript(()=>{
  navigator.mediaDevices.getUserMedia=async opts=>{
   if(opts.video.facingMode!=='user')throw Error('front camera expected')
   const image=new Image()
   image.src='/h5/static/avatars/f1.jpg'
   await image.decode()
   const c=document.createElement('canvas')
   c.width=c.height=640
   const stream=c.captureStream(10)
   const timer=setInterval(()=>stream.getVideoTracks()[0].readyState==='ended'?clearInterval(timer):c.getContext('2d').drawImage(image,0,0,640,640),90)
   return stream
  }
 })
 await p.goto(root+'/h5/#/pages/login')
 await p.locator('.authTab').last().click()
 const inputs=p.locator('.flField input')
 const no='2025108033'+String(Math.floor(Math.random()*89)+10)
 await inputs.first().fill(no)
 await inputs.nth(1).fill('测试同学')
 for(const [i,label] of ['计算机与大数据学院','软件工程'].entries()){
   await p.locator('.flSelect').nth(i).click()
   await p.locator('.optRow').filter({hasText:label}).first().click()
 }
 await inputs.last().fill('student-test')
 await p.locator('.loginBtn').click()
 const click=text=>p.getByText(text,{exact:true}).first().click()
 const shoot=async()=>{
  await p.waitForFunction(()=>{const b=[...document.querySelectorAll('uni-button')].find(e=>e.textContent.trim()==='拍照');return b && !b.hasAttribute('disabled') && document.querySelector('.selfieVideo video')?.readyState>=2})
  await click('拍照')
  await p.waitForFunction(()=>[...document.querySelectorAll('uni-button')].some(e=>e.textContent.trim()==='重拍'))
 }
 await shoot()
 await click('重拍')
 await shoot()
 await p.screenshot({path:'output/class-labels-20261227/selfie.png'})
 await click('使用这张照片')
 await p.locator('.meAvatar').waitFor()
 await p.waitForFunction(()=>document.querySelector('.meAvatar img')?.src.startsWith('data:image/jpeg'))
 assert.match(await p.locator('body').innerText(),/软工253/)
 await p.reload()
 await p.waitForFunction(()=>document.querySelector('.meAvatar img')?.src.startsWith('data:image/jpeg'))
 const token=await p.evaluate(()=>localStorage.getItem('ljt-token'))
 const api=root+'/api/v1'
 const apply=await p.request.put(api+'/activities/A-101/enrollment',{headers:{Authorization:'Bearer '+token,'Idempotency-Key':crypto.randomUUID()},data:{active:true}})
 assert.equal(apply.status(),200,await apply.text())
 const leader=await (await p.request.post(api+'/sessions',{data:{account:'c28',password:'demo123'}})).json()
 await p.evaluate(t=>localStorage.setItem('ljt-token',t),leader.token)
 const queue=p.waitForResponse(r=>r.url().endsWith('/activities/A-101/applications'))
 await p.goto(root+'/h5/?qa=review#/pages/review-applications?id=A-101')
 const item=(await (await queue).json()).items.find(it=>it.account===no)
 assert.ok(item.avatar?.startsWith('data:image/jpeg;base64,'))
 const img=p.locator('.appCard').filter({hasText:no}).locator('.appAvatar img')
 await img.waitFor({state:'attached'})
 assert(await img.evaluate((n,url)=>n.src===url && n.complete && n.naturalWidth===84,item.avatar))
 console.log('PASS matching review thumbnail')
 assert.deepEqual(errors,[])
 console.log('PASS register, front camera, retake, face check, private avatar reload')
} catch(e){
 console.log(errors,(await p.locator('body').innerText()).slice(0,220))
 throw e
}finally{await b.close()}
