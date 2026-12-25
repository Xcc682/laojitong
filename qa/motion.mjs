// Replay the real component's CSS timeline. Measure freely running interruptions separately.
import assert from 'node:assert/strict'
import fs from 'node:fs'
import { chromium } from '../web/node_modules/playwright/index.mjs'

const browser = await chromium.launch({channel:'chrome'})
const root = 'output/motion'
const PORT = process.env.QA_PORT || '19276'
const API = `http://127.0.0.1:${PORT}/api/v1`
const H5 = process.env.LJT_MINI_URL || 'http://127.0.0.1:5187'
const errors = []
const samples = [['before',-1],['first',0],['move',48],['move',98],['middle',180],['move',250],['last',350],['settled',450]]

async function capture(p, reducedMotion, target) {
  const dir = root+'/'+(reducedMotion?'reduce':'normal')+'-'+target
  fs.mkdirSync(dir,{recursive:true})
  const clip = {x:0,y:750,width:390,height:94}
  const frames = []
  let timing
  for (const [phase,time] of samples) {
    if (time===0) {
      timing = await p.evaluate(async i=>{
        const dock = document.querySelector('.dockTrack')
        dock.querySelectorAll('.dockItem')[i].click()
        await new Promise(requestAnimationFrame)
        window.dockAnimations=document.getAnimations().filter(a=>a.effect.getTiming().iterations===1)
        for (const a of window.dockAnimations) a.pause()
        return window.dockAnimations.filter(a=>dock.contains(a.effect.target)).map(a=>({
          name:a.transitionProperty || a.animationName, class:a.effect.target.className, ...a.effect.getTiming()
        }))
      },target)
    }
    const geometry = await p.evaluate(async t=>{
      if(t>=0) for (const a of window.dockAnimations) {
        if(t>=450) a.finish()
        else a.currentTime=t
      }
      await new Promise(requestAnimationFrame)
      const lens=document.querySelector('.dockLens')
      const box=lens.getBoundingClientRect()
      const selected=document.querySelector('.dockItem.chosen').getBoundingClientRect()
      return {x:box.x,width:box.width,selectedX:selected.x,shadow:getComputedStyle(lens).boxShadow,
        opacity:getComputedStyle(lens).opacity,hit:document.elementFromPoint(selected.x+20,selected.y+15).closest('.dockItem')?.innerText}
    },time)
    const file='0'+frames.length+'.png'
    await p.screenshot({clip,path:dir+'/'+file})
    frames.push({file,phase,time,...geometry})
  }
  const xs=frames.map(f=>f.x)
  assert.ok(frames.every(f=>f.hit && f.opacity==='1' && f.shadow===frames[0].shadow))
  assert.ok(Math.abs(xs.at(-1)-frames.at(-1).selectedX)<1)
  if(reducedMotion) {
    assert.ok(xs.slice(1).every(x=>Math.abs(x-xs.at(-1))<1))
    assert.equal(timing.length,0)
  } else {
    assert.ok(Math.abs(xs[0]-xs[1])<1)
    assert.ok(Math.abs(xs[2]-xs[0])>10 && Math.abs(xs[2]-xs.at(-1))>10)
    assert.ok(xs.slice(1).every((x,i)=>(x-xs[i])*(target-1)>=-0.5))
  }
  const report={reducedMotion,clip,setup:'学生甲登录'+(target===0?'，进入我的':''),interaction:target===0?'我的 → 首页':'首页 → 我的',
    timing,frames,findings:[],limitations:'Chromium H5, sampled CSS times in ms. Excludes the remote desktop transport and frame pacing.'}
  fs.writeFileSync(dir+'/report.json',JSON.stringify(report,null,2))
  const images=frames.map(f=>'<figure><img src="data:image/png;base64,'+fs.readFileSync(dir+'/'+f.file).toString('base64')+'"><figcaption>'+f.phase+' '+f.time+'ms</figcaption></figure>').join('')
  const gallery=await browser.newPage({viewport:{width:780,height:488}})
  const html='<meta charset="utf-8"><style>body{margin:0;background:#f5faf8;font:14px system-ui}main{display:grid;grid-template-columns:390px 390px}figure{margin:0;height:122px}figcaption{padding:3px 18px}img{display:block}</style><main>'+images+'</main>'
  await gallery.setContent(html)
  await gallery.screenshot({path:dir+'/filmstrip.png'})
  await gallery.close()
  fs.writeFileSync(dir+'/index.html',html+'<input type="range" min="0" max="7" value="0" oninput="frame.src=document.images[this.value].src"><img id="frame"><script>frame.src=document.images[0].src</script>')
  console.log(dir,xs.map(Math.round))
}

try {
  for(const reduced of [false,true]) {
    const p=await browser.newPage({viewport:{width:390,height:844},hasTouch:true,reducedMotion:reduced?'reduce':'no-preference'})
    p.setDefaultTimeout(8000)
    p.on('pageerror',e=>errors.push(e.message))
    await p.route('**/api/v1/**',async r=>{try{await r.fulfill({response:await r.fetch({url:r.request().url().replace(/^.*\/api\/v1/,API)})})}catch(e){if(!/Target closed|context disposed|aborted/i.test(String(e?.message||e)))throw e}})
    await p.addInitScript(()=>sessionStorage.signedOut='1')
    await p.goto(H5)
    await p.getByText('进入劳纪通',{exact:true}).click()
    await p.locator('.act').first().waitFor()
    await p.waitForTimeout(550)
    await capture(p,reduced,2)
    await p.locator('.profileHead').waitFor()
    await capture(p,reduced,0)
    const tabs=p.locator('.dockItem:visible')
    for (const width of [320,390,430]) {
      await p.setViewportSize({width,height:844})
      for (const [selector,index] of [['.chip',2],['.chip',0],['.dockItem',2],['.dockItem',0],['.dockItem',2],['.segmented .seg',1],['.segmented .seg',3]]) {
        await p.locator(selector).nth(index).tap()
        await p.waitForTimeout(45)
        assert.ok(await p.locator(selector).nth(index).evaluate(e=>e.matches('.on,.chosen')))
      }
      await p.waitForTimeout(400)
      for (const [item,lens] of [['.segmented .seg.on','.segmentLens'],['.dockItem.chosen','.dockLens']]) {
        const a=await p.locator(item).boundingBox(), b=await p.locator(lens).boundingBox()
        assert.ok(Math.abs(a.x-b.x)<1 && a.height>=44 && a.x+a.width<=width)
      }
      await tabs.nth(0).tap()
      await p.locator('.act').first().waitFor()
    }
    await p.setViewportSize({width:390,height:844})
    await p.waitForTimeout(450)
    await p.evaluate(()=>{
      window.positions=[]
      function sample(){
        const dock=document.querySelector('.dockTrack')
        if(dock) {
          const selected=dock.querySelector('.chosen')
          const x=dock.querySelector('.dockLens').getBoundingClientRect().x
          window.positions.push([selected.innerText,x,selected.getBoundingClientRect().x])
        }
        window.sampling=requestAnimationFrame(sample)
      }
      sample()
    })
    await tabs.nth(1).tap()
    await p.waitForURL('**/pages/attendance?**')
    await p.locator('.attendancePage .dockItem.chosen').waitFor()
    await p.waitForTimeout(450)
    await tabs.nth(2).tap()
    await p.locator('.profileHead').waitFor()
    await p.waitForTimeout(450)
    const path=await p.evaluate(()=>{cancelAnimationFrame(window.sampling);return window.positions})
    for(const label of ['签到/签退','我的']) {
      const travel=path.filter(([name])=>name===label).map(([,x,end])=>end-x)
      assert.ok(travel.length && Math.abs(travel.at(-1))<1,label+' did not settle')
      if(reduced)assert.ok(travel.every(dx=>Math.abs(dx)<1),label+' showed a moving lens in reduced motion')
      else assert.ok(travel.some(dx=>dx>5 && dx<104),label+' did not slide')
    }
    await p.close()
  }
  assert.deepEqual(errors,[])
  console.log('PASS motion, reduced motion, interrupted taps, filter alignment and attendance return')
} finally {await browser.close()}
