// Run against a fresh QA seed. No writes to the demo database.
import { chromium } from '../web/node_modules/playwright/index.mjs'
import assert from 'node:assert/strict'
import fs from 'node:fs'
const port = process.env.QA_PORT || '19280'
assert.match(port,/^192(7[6-9]|80)$/)
const api = 'http://127.0.0.1:'+port+'/api/v1'
const WEB = process.env.QA_WEB || 'http://127.0.0.1:5186'
const H5 = process.env.LJT_MINI_URL || 'http://127.0.0.1:5187'
const dir = 'output/playwright/hig-'+(process.argv[2] || 'current')
fs.mkdirSync(dir,{recursive:true})
const browser = await chromium.launch({channel:'chrome'})
const errors = [], report = []
const click = (p, s) => p.getByText(s,{exact:true}).filter({visible:true}).first().click()
async function open(mobile, account) {
 const p = await browser.newPage({viewport:{width:390,height:844},hasTouch:true,permissions:['geolocation'],geolocation:{latitude:25.4493,longitude:119.0043,accuracy:8}})
 p.setDefaultTimeout(9000)
 p.on('pageerror',e=>errors.push(e.message))
 await p.addInitScript(()=>sessionStorage.signedOut='1')
 await p.route('**/api/v1/**',async r=>r.fulfill({response:await r.fetch({url:r.request().url().replace(/^.*\/api\/v1/,api)})}))
 await p.goto(mobile?H5:WEB)
 if(mobile) await click(p,account)
 return p
}
async function shot(p,name,widths=[320,390,1280]){
 await p.waitForTimeout(420)
 for(const width of widths){
  const height=width===320?568:width===1280?768:844
  await p.setViewportSize({width,height})
  await p.waitForTimeout(260)
  const info=await p.evaluate(()=>{
    const overs=[]
    for(const e of document.querySelectorAll('.el-drawer__body,.el-dialog__body,.workspace,.paper,.projLayout,.projCard,.projLive,.fsFooter,.wrap,.visitSheet,.fieldCard,.actFoot,.dockItem,.blockHeading,.commands,.loginForm,.sheetPanel,.loginPanel,.tabs,.el-drawer__footer,aside,.el-dialog__footer,.el-form,.rosterStats')){
      if(e.clientWidth && e.scrollWidth>e.clientWidth+2 && !['auto','scroll'].includes(getComputedStyle(e).overflowX)) overs.push(e.className+':'+(e.scrollWidth-e.clientWidth))
    }
    const nav=document.querySelector('.shell nav')
    if(nav && nav.scrollWidth > nav.clientWidth+1)overs.push('nav:'+ (nav.scrollWidth-nav.clientWidth))
    const button=document.querySelector('.dockItem')
    const dock=document.querySelector('.glassDock')
    const d=dock?.getBoundingClientRect()
    return {page:document.documentElement.scrollWidth-innerWidth,overs,
      ...(dock?{dock:[Math.round(d.left),Math.round(innerHeight-d.bottom),button.clientHeight,getComputedStyle(dock).backdropFilter]}:{})}
  })
  if(info.dock){
    assert.ok(info.dock[2]>=44 && info.dock[1]>=10)
    if(name==='contrast')assert.equal(info.dock[3],'none')
    else assert.match(info.dock[3],/blur/)
  }
  if(name==='pin'){
    // P0D：地图从导航栏下沿铺满窗口，卡片在可用区域（导航栏下沿至底栏上沿）居中。
    const geo=await p.evaluate(()=>{
      const s=document.querySelector('.visitSheet')?.getBoundingClientRect()
      const map=document.querySelector('.mapLayer')?.getBoundingClientRect()
      const dock=[...document.querySelectorAll('.glassDock')].map(e=>e.getBoundingClientRect()).find(b=>b.width>0&&b.top<innerHeight)
      return s&&{rect:{x:s.x,y:s.y,w:s.width,h:s.height,bottom:s.bottom},top:map?map.top:0,bottom:dock?dock.top:innerHeight}
    })
    assert.ok(geo,'未找到签到卡片')
    assert.ok(Math.abs(geo.rect.x + geo.rect.w/2-width/2)<2,'签到卡片横向不居中')
    const want=(geo.top+geo.bottom)/2
    assert.ok(Math.abs(geo.rect.y + geo.rect.h/2-want)<4,`签到卡片未在可用区域居中 center=${(geo.rect.y+geo.rect.h/2).toFixed(1)} want=${want.toFixed(1)}`)
    assert.ok(geo.rect.y>=geo.top-1 && geo.rect.bottom<=geo.bottom+1,'签到卡片越出可用区域')
    const markerLoc=p.locator('.siteCanvas .yourLocation:visible').first()
    if(await markerLoc.count()){
      const marker=await markerLoc.boundingBox()
      // P0D 地图铺满后标记点在可用区域内、位于卡片上沿附近（允许 6px 内的圆角/描边重叠），不得被卡片整体遮住。
      assert.ok(marker && marker.y>geo.top && marker.y+marker.height<=geo.rect.y+6,'位置点必须露出 marker='+JSON.stringify(marker)+' sheetTop='+geo.rect.y)
    }
  }
  if(name==='settings'||name==='preview'){
    const modal=await p.locator('.el-dialog:visible').last().boundingBox()
    assert.ok(modal && modal.y>=0 && modal.y+modal.height<=height && Math.abs(modal.y*2+modal.height-height)<4)
  }
  report.push({name,width,...info})
  if(info.page>1 || info.overs.length)errors.push([name,width,info])
  await p.screenshot({path:dir+'/'+name+'-'+width+'.png'})
 }
}
async function student(){
 const p=await open(true,'学生甲')
 await shot(p,'login',[320,390,430])
 await click(p,'进入劳纪通')
 await p.locator('.act').first().waitFor()
 await shot(p,'feed',[320,390,430])
 await p.evaluate(()=>window.scrollTo(0,246))
 await shot(p,'scroll',[390])
 await p.emulateMedia({reducedMotion:'reduce',contrast:'more'})
 await shot(p,'contrast',[390])
 await p.emulateMedia({reducedMotion:'no-preference',contrast:'no-preference'})
 await p.locator('.dockItem').nth(2).press('Enter')
 await p.locator('.idRow').waitFor()
 await p.locator('.dockItem').first().press('Space')
 await p.locator('.act').first().waitFor()
 await p.locator('.dockItem').nth(1).tap()
 await p.locator('.codeEntry input').waitFor()
 await shot(p,'pin',[320,390,430])
 await p.locator('.dockItem').nth(2).tap()
 await p.locator('.idRow').waitFor()
 await shot(p,'mine',[320,390,430])
 await p.locator('.dockItem').first().tap()
 await p.locator('.act').first().waitFor()
 await p.evaluate(()=>window.scrollTo(0,document.documentElement.scrollHeight))
 await shot(p,'last',[430])
 assert.ok(await p.evaluate(()=>[...document.querySelectorAll('.act')].at(-1).getBoundingClientRect().bottom<=document.querySelector('.glassDock').getBoundingClientRect().top))
 await p.close()
}
async function admin(audit){
 const p=await open(false)
 if(!audit)await shot(p,'web-login')
 await click(p,'进入工作台')
 if(audit) await click(p,'认定审核')
 await p.locator('tbody tr').first().waitFor()
 if(audit){
   await shot(p,'audit')
   await p.locator('tbody tr').filter({hasText:'待认定'}).first().click()
   await p.locator('.el-drawer:visible').waitFor()
   await shot(p,'review')
   await click(p,'确认认定')
   await p.locator('.pvDialog').waitFor()
   await shot(p,'preview')
   await p.keyboard.press('Escape')
   await p.locator('.pvDialog:visible').waitFor({state:'hidden'})
   await p.keyboard.press('Escape')
   await p.locator('.el-drawer:visible').waitFor({state:'hidden'})
   await click(p,'学期统计')
   await p.locator('.ledger tbody tr').first().waitFor()
   await shot(p,'statistics')
   await p.locator('.ledger tbody tr').first().click()
   await p.locator('button.link').filter({hasText:'明细'}).first().click()
   await shot(p,'student-detail')
 }else{
   await shot(p,'dashboard')
   await click(p,'新建活动')
   await shot(p,'editor')
   await p.keyboard.press('Escape')
   await click(p,'活动管理')
   await shot(p,'activities')
   await click(p,'劳动核实')
   await shot(p,'verify')
   await p.locator('tbody tr').filter({hasText:'待核实'}).first().click()
   await shot(p,'host-review')
   await p.keyboard.press('Escape')
   await p.locator('.el-drawer:visible').waitFor({state:'hidden'})
   await click(p,'现场签到')
   await shot(p,'roster-list')
   await p.locator('tbody tr').filter({hasText:'图书馆志愿引导'}).first().click()
   await shot(p,'roster')
   await click(p,'现场设置')
   await shot(p,'settings')
   await p.keyboard.press('Escape')
   await p.locator('.commands button').filter({hasText:'展示签到'}).first().click()
   await p.locator('.projCode').waitFor()
   await shot(p,'projector')
 }
 await p.close()
}
try {
 await Promise.all([student(),admin(false),admin(true)])
 console.log('views',report.length,'issues',JSON.stringify(errors))
 assert.deepEqual(errors,[])
} finally {
 fs.writeFileSync(dir+'/metrics.json',JSON.stringify({report,errors},null,2))
 await browser.close()
}