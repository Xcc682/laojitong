import {chromium} from '../web/node_modules/playwright/index.mjs'
import assert from 'node:assert/strict'
const browser=await chromium.launch({channel:'chrome'})
const site=process.env.LJT_UI_HOST || '127.0.0.1'
const API='http://127.0.0.1:'+(process.env.QA_PORT||'19276')+'/api/v1'
const WEB=process.env.QA_WEB||('http://'+site+':5186')
const H5=process.env.LJT_MINI_URL||('http://'+site+':5187')
const errors=[]
const text=(p,t)=>p.getByText(t,{exact:true}).filter({visible:true}).first()
const click=async(p,t)=>text(p,t).click()
const open=async(width,port)=>{
 const p=await browser.newPage({viewport:{width,height:width>500?900:844},deviceScaleFactor:1})
 p.setDefaultTimeout(6500)
 p.on('pageerror',e=>errors.push(e.message))
 await p.route('**/api/v1/**',async r=>r.fulfill({response:await r.fetch({url:r.request().url().replace(/^.*\/api\/v1/,API)})}))
 await p.addInitScript(()=>sessionStorage.signedOut='1')
 await p.goto(port===5186?WEB:H5)
 return p
}
async function snap(p,name){
 await p.waitForTimeout(380)
 const w=p.viewportSize().width
 await p.screenshot({path:'output/playwright/polish-'+w+'-'+name+'.png'})
 assert.ok(await p.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1),name+' overflow')
}
try{
 for(const role of ['认定审核','工作台']){
 const p=await open(1280,5186)
 await text(p,'管理员登录').waitFor()
 const details=await p.evaluate(()=>[isSecureContext,typeof crypto.randomUUID])
 console.log(role,details)
 if(site!=='127.0.0.1' && site!=='localhost') assert.equal(details[0],false)
 const keys=[]
 p.on('request',r=>{if(r.url().includes('/api/v1/') && r.method()==='POST')keys.push(r.headers()['idempotency-key'])})
 await snap(p,'login-'+role)
 await click(p,'进入工作台')
 if(role==='认定审核')await click(p,role)
 await text(p,role==='工作台'?'新建活动':'学期统计').waitFor()
 assert.match(keys[0],/^[0-9a-f-]{36}$/)
 await snap(p,role)
 if(role==='认定审核'){await click(p,'学期统计');await snap(p,'stats')}
 await p.close()
 }
 for(const width of [390,320,430]){
 const p=await open(width,5187)
 await click(p,'学生乙')
 await snap(p,'student')
 await click(p,'进入劳纪通')
 await text(p,'校园活动').waitFor()
 await snap(p,'feed')
 await p.locator('.act').first().click()
 await p.locator('.dTitle').waitFor()
 await snap(p,'detail')
 await p.goBack()
 await click(p,'我的')
 await text(p,'苏明远').waitFor()
 await p.locator('.idRow').waitFor()
 await snap(p,'profile')
 await p.locator('.rec').first().click()
 await text(p,'申请核对').waitFor()
 await snap(p,'record')
 assert.equal(await p.locator('textarea').count(),0)
 await click(p,'申请核对')
 await p.waitForURL('**/pages/apply?**')
 const note=p.locator('textarea').last()
 await note.fill('工具归还时手机已关机')
 await snap(p,'apply')
 await p.goBack()
 await click(p,'申请核对')
 await note.waitFor()
 await p.waitForTimeout(300)
 assert.equal(await note.inputValue(),'工具归还时手机已关机')
 await p.goBack()
 await p.goBack()
 await p.locator('.idRow').click()
 await text(p,'stu2').waitFor()
 await snap(p,'info')
 await p.locator('.profilePage .switchBtn').waitFor()
 await p.waitForTimeout(500)
 await p.evaluate(()=>window.scrollTo(0,0))
 await p.waitForTimeout(160)
 await p.locator('.profilePage .switchBtn').click()
 await snap(p,'sheet')
 await p.locator('.sheetBtnGhost').click()
 await p.goBack()
 await click(p,'首页')
 await text(p,'全部校区').waitFor()
 await p.locator('.search input').fill('不存在的地点')
 await p.locator('.empty').click()
 await p.locator('.act').first().waitFor()
 console.log('profile, draft, filter',width)
 await p.close()
 }
 assert.deepEqual(errors,[])
}finally{await browser.close()}
