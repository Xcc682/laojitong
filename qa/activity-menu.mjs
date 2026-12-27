import { chromium } from '../web/node_modules/playwright/index.mjs'
import assert from 'node:assert/strict'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
const base='http://127.0.0.1:19292'
const dist=fileURLToPath(new URL('../mini/dist/build/h5/',import.meta.url))
const browser=await chromium.launch({channel:'chrome'})
const page=await browser.newPage({viewport:{width:390,height:844},timezoneId:'Asia/Shanghai'})
page.setDefaultTimeout(5000)
const errors=[]
page.on('pageerror',e=>errors.push(e.message))
let headers
try{
  const {token}=await (await page.request.post(base+'/api/v1/sessions',{data:{account:'stu1',password:'demo123'}})).json()
  headers={Authorization:'Bearer '+token}
  const state=await (await page.request.get(base+'/api/v1/state',{headers})).json()
  const sample=state.activities.find(a=>a.status==='published')
  const now=Date.parse(state.server_time)
  const time=hour=>new Date(now+hour*36e5).toISOString()
  const row=(id,h,extra={})=>({...sample,id,title:id,leading:false,enrollment_state:'',joined:false,has_leader:true,status:'published',count:2,capacity:20,signup_start:time(-5),deadline:time(h),start_at:time(20-h),end_at:time(21-h),...extra})
  state.activities=[row('图书整理',2,{enrollment_state:'left',enrollment_action:'withdraw'}),row('名额已满场次',1,{count:20,enrollment_state:'left',enrollment_action:'withdraw'}),row('礼堂清扫',3,{signup_start:time(2)}),row('食堂引导',4,{joined:true,enrollment_state:'active'}),row('操场清扫',5,{enrollment_state:'pending'}),row('社区服务',-1,{enrollment_state:'left',enrollment_action:'withdraw'}),row('撤销场次',-1,{status:'cancelled'}),row('校内巡逻',-2,{status:'closed'}),row('内部草稿',-3,{status:'draft'})]
  await page.route('**/h5/**',r=>r.fulfill({path:path.join(dist,new URL(r.request().url()).pathname.slice(4)||'index.html')}))
  await page.route('**/api/v1/state',r=>r.fulfill({json:state}))
  await page.addInitScript(t=>localStorage.setItem('ljt-token',t),token)
  await page.goto(base+'/h5/#/pages/home')
  const titles=()=>page.locator('.actTitle').allInnerTexts()
  const menu=page.locator('.activityMenu')
  const open=async(type)=>{
    await page.locator('.'+type+'Trigger').click()
    await menu.waitFor()
    assert.equal(await menu.locator('.selected').count(),1)
  }
  const choose=async(label)=>{
    await menu.locator('.activityChoice').filter({hasText:label}).click()
    await menu.waitFor({state:'hidden'})
  }
  await page.locator('.actTitle').first().waitFor()
  const cur=await titles()
  assert.equal(cur.length,6)
  assert.deepEqual(cur,['图书整理','食堂引导','操场清扫','礼堂清扫','名额已满场次','社区服务'])
  for(const [title,label] of [['图书整理','立即报名'],['食堂引导','报名成功'],['操场清扫','待审核'],['名额已满场次','名额已满'],['社区服务','报名已截止']]){
    const card=page.locator('.act').filter({hasText:title})
    assert.equal((await card.locator('.actBtn').innerText()).trim(),label)
    assert.doesNotMatch(await card.innerText(),/已撤回/)
  }
  for(const [width,height] of [[390,844],[320,568]]){
    await page.setViewportSize({width,height})
    await page.locator('.activityTools').evaluate(el=>el.scrollIntoView({block:'center'}))
    await page.waitForTimeout(320)
    await page.screenshot({path:'output/campus-1227/home-'+width+'.png'})
    await open('status')
    const box=await menu.boundingBox()
    assert(box.x>=0&&box.y>=0&&box.y+box.height<=height,JSON.stringify(box))
    await page.screenshot({path:'output/campus-1227/menu-'+width+'.png'})
    await choose('当前活动')
  }
  for(const [label,want] of [['历史活动',['校内巡逻']],['即将开放',['礼堂清扫']],['正在报名',['图书整理','食堂引导','操场清扫']],['已报名',['食堂引导']],['待审核',['操场清扫']],['名额已满',['名额已满场次']],['报名截止',['社区服务']],['当前活动',cur]]){
    await open('status')
    await choose(label)
    assert.deepEqual(await titles(),want)
  }
  for(const [label,reverse] of [['截止远到近',true],['活动近到远',true],['活动远到近',false],['截止近到远',false]]){
    await open('sort')
    await choose(label)
    assert.deepEqual(await titles(),reverse?[cur[0],cur[2],cur[1],...cur.slice(3)]:cur)
  }
  await page.locator('.refine').click()
  assert.equal(await page.locator('.selectPill').count(),2)
  await page.goto(base+'/h5/#/pages/detail?id='+encodeURIComponent('图书整理'))
  await page.locator('.enrollBtn').waitFor()
  assert.equal((await page.locator('.enrollBtn').innerText()).trim(),'立即报名')
  assert.doesNotMatch(await page.locator('body').innerText(),/已撤回/)
  const joined={joined:true,enrollment_state:'active',start_at:time(-1),end_at:time(1),attendance_mode:'code'}
  const grace={...joined,end_at:time(-2/60)}
  state.activities.push(
    row('已完成',-7,{...joined,status:'out'}),
    row('已退宽限',-7,{...grace,status:'out'}),
    row('漏签',-6,{...grace,status:'in'}),
    row('待打卡',-5,{...joined,status:'in'}),
    row('计时中',-4,{...joined,status:'in'}),
    row('打扫宿舍',-3,{...grace,status:'out'}),
    row('带队宽限',-3,{...grace,status:'out',joined:false,enrollment_state:'',leading:true}),
    row('即将开场',-2,{...joined,start_at:time(0.5)}),
    row('已过期未开场',-1,{end_at:time(-1),start_at:time(-2)}),
    row('未参加的场次',-2,{...grace,status:'out',joined:false,enrollment_state:''}),
  )
  state.records=['打扫宿舍','计时中','已完成','已退宽限'].map(id=>({id,activity_id:id,status:'active',in_at:time(-0.5),out_at:id==='已完成'||id==='已退宽限'?time(-0.1):null}))
  await page.goto(base+'/h5/#/pages/home')
  await page.reload()
  const card=id=>page.locator('.act').filter({hasText:id})
  await card('打扫宿舍').waitFor()
  assert.deepEqual((await titles()).slice(0,6),['打扫宿舍','待打卡','计时中','带队宽限','即将开场','图书整理'])
  for(const [id,stage,action] of [['打扫宿舍','活动已结束','待签退'],['带队宽限','活动已结束','现场管理'],['待打卡','活动中','待签到'],['计时中','活动中','待签退'],['已完成','活动中','已签退']]){
    assert.equal((await card(id).locator('.stageChip').innerText()).trim(),stage)
    assert.equal((await card(id).locator('.actBtn').innerText()).trim(),action)
  }
  assert.equal(await card('打扫宿舍').locator('.graceRow').count(),0)
  assert.equal(await card('带队宽限').locator('.graceRow').count(),0)
  assert.doesNotMatch(await page.locator('body').innerText(),/签退截止/)
  await open('status')
  await choose('历史活动')
  assert.deepEqual((await titles()).sort(),['校内巡逻','未参加的场次','已过期未开场','漏签','已退宽限'].sort())
  assert.equal((await card('已退宽限').locator('.actBtn').innerText()).trim(),'查看详情')
  assert.equal((await card('漏签').locator('.actBtn').innerText()).trim(),'查看详情')
  await open('status')
  await choose('当前活动')
  await card('打扫宿舍').locator('.actBtn').click()
  await page.locator('.submitAttendance').waitFor()
  assert.match(await page.locator('.submitAttendance').innerText(),/签退/)
  assert.deepEqual(errors,[])
  console.log('PASS 8 activity filters, 4 sort orders, 320/390, dates and areas')
} catch(e){console.log(errors);throw e}
finally{
  if(headers)await page.request.delete(base+'/api/v1/sessions/current',{headers}).catch(()=>{})
  await browser.close()
}
