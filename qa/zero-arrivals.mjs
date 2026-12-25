// 独立验收库。1 人报名、0 人签到，学生兼任带队。
// 2026-12-25 迁移：发布带报名区间与带队学生；学生申请由本场带队学生审核通过后才计入正式人数。
import {chromium} from '../web/node_modules/playwright/index.mjs'
import assert from 'node:assert/strict'
const port=process.env.QA_PORT || '19280'
assert.match(port,/^192(7[6-9]|80)$/)
const host=process.env.LJT_UI_HOST||'127.0.0.1'
const api='http://127.0.0.1:'+port+'/api/v1'
const web=process.env.QA_WEB||('http://'+host+':5186')
const h5=process.env.LJT_MINI_URL||('http://'+host+':5187')
const b=await chromium.launch({channel:'chrome'})
const errors=[]
async function page(mini){
 const p=await b.newPage({viewport:mini?{width:390,height:844}:{width:1360,height:940}})
 p.setDefaultTimeout(12000)
 p.on('pageerror',e=>errors.push(e.message))
 await p.addInitScript(()=>sessionStorage.signedOut='1')
 await p.route('**/api/v1/**',async route=>{
  const response=await route.fetch({url:route.request().url().replace(/^.*\/api\/v1/,api)})
  await route.fulfill({response})
 })
 await p.goto(mini?h5:web)
 return p
}
async function click(p,t){await p.getByText(t,{exact:true}).filter({visible:true}).first().click()}
async function apiCall(path,token,body,method){const r=await fetch(api+path,{method:method||(body?'POST':'GET'),headers:{'Content-Type':'application/json',Authorization:'Bearer '+token,'X-Device-Id':'qa-field-s02','Idempotency-Key':crypto.randomUUID()},body:body?JSON.stringify(body):undefined});const d=await r.json();assert.ok(r.ok,path+' '+(d.message||r.status));return d}
try{
 const h=await page(false)
 await click(h,'进入工作台')
 await h.locator('tbody tr').first().waitFor()
 const auth=await h.evaluate(()=>sessionStorage.ljt)
 const sign=async account=>(await apiCall('/sessions','',{account,password:'demo123'})).token
 const student=await sign('s01')
 const leader=await sign('stu2')
 const audit=await sign('audit')
 const start=Date.now()+12000
 const time=t=>new Date(t).toISOString()
 const title='零到场验收 '+start
 const x=await apiCall('/activities',auth,{title,campus:'学园校区',place:'图书馆大厅',task:'整理书架与归还图书',standard:'书架整洁图书归位',capacity:5,publish:true,signup_start:time(Date.now()-60000),deadline:time(start),start_at:time(start),end_at:time(start+180000),leader_accounts:['stu2'],geo_lat:25.4493,geo_lng:119.0043,geo_radius_m:150,attendance_mode:'code'})
 const base='/activities/'+x.id
 const state=async()=>(await apiCall('/state',auth)).activities.find(a=>a.id===x.id)
 const apply=await apiCall(base+'/enrollment',student,{active:true},'PUT')
 assert.equal(apply.enrollment_state,'pending')
 const approved=await apiCall(base+'/applications/'+apply.id,leader,{approve:true,version:apply.version})
 assert.equal(approved.enrollment_state,'active')
 assert.ok(approved.record_id)
 assert.equal((await state()).count,1)
 await apiCall(base+'/actions',auth,{action:'open',version:(await state()).version})
 const s=await page(true)
 await click(s,'学生乙')
 await click(s,'进入劳纪通')
 await click(s,'我的')
 await s.locator('.myActivities').waitFor()
 await s.locator('.myActivities').click()
 const card=s.locator('.assignedCard').filter({hasText:title})
 await card.waitFor()
 assert.ok((await card.innerText()).includes('0/1 人签到'),'带队卡片应显示 0/1 人签到: '+(await card.innerText()).replace(/\s+/g,' '))
 await card.click()
 await s.locator('.digits').waitFor()
 await s.waitForTimeout(Math.max(0,start+1000-Date.now()))
 await apiCall(base+'/actions',auth,{action:'switch_out',version:(await state()).version})
 await s.locator('.fcBadge').filter({hasText:'签退进行中'}).waitFor()
 const clean=async l=>(await l.innerText()).replace(/\s/g,'')
 assert.equal(await clean(s.locator('.stripStat').first()),'已签退0/0人')
 assert.equal(await clean(s.locator('.stripStat').last()),'未签退0人')
 assert.equal(await s.locator('.liveBarFill').evaluate(e=>e.style.width),'0%')
 await h.reload()
 await click(h,'现场签到')
 await h.locator('tbody tr').filter({hasText:title}).first().click()
 assert.equal(await clean(h.locator('.rsMain b').first()),'1/5')
 assert.equal(await clean(h.locator('.rsPending b').first()),'0')
 assert.deepEqual(await h.locator('.rsChip b').allTextContents(),['0','0','0'])
 await click(h,'展示签退码')
 await h.locator('.projCode').waitFor()
 assert.equal(await clean(h.locator('.projStats b').first()),'0/0人')
 assert.equal(await clean(h.locator('.projStats b').last()),'0人')
 const report=await apiCall('/reports/activities?format=json&activity_id='+x.id,audit)
 assert.equal(report.rows.length,1)
 assert.equal(report.rows[0].minutes,0)
 assert.equal(report.rows[0].time_source,'无')
 assert.deepEqual(errors,[])
 console.log('零到场',x.id,'已报 1 人，现场名单、带队端、投屏 0 签到、0 签退，导出 1 条 0 分钟')
}finally{await b.close()}
