import { chromium } from '../web/node_modules/playwright/index.mjs'
import assert from 'node:assert/strict'
import { wgs84ToGcj02 } from '../web/src/amapGeo.js'
import path from 'node:path'

const base='http://127.0.0.1:19292'
const browser=await chromium.launch({channel:'chrome'})
const page=await browser.newPage()
page.setDefaultTimeout(5500)
let headers
try {
  const {token}=await (await page.request.post(base+'/api/v1/sessions',{data:{account:'admin',password:'demo123'}})).json()
  headers={Authorization:'Bearer '+token}
  const state=await (await page.request.get(base+'/api/v1/state',{headers})).json()
  const demo=state.students.find(s=>s.account==='stu1')
  assert.match(demo.student_no,/^\d{12}$/)
  state.students.push({name:'陈希',student_no:'202519999101',account:'202519999101',college_id:'other',class_name:'软工251',is_demo:false})
  await page.addInitScript(t=>sessionStorage.ljt=t, token)
  await page.route('**/*', r=>{
    const url=new URL(r.request().url())
    if(url.origin!==base)return r.abort()
    if(url.pathname==='/api/v1/state')return r.fulfill({json:state})
    if(url.pathname.startsWith('/api/'))return r.fulfill({json:{}})
    return r.fulfill({path:path.join('web/dist',url.pathname==='/'?'index.html':url.pathname)})
  })
  await page.goto(base)
  await page.getByRole('button',{name:'新建活动'}).first().click()
  const input=page.locator('.leaderPicker input').first()
  for (const [key,name] of [['陈希','陈希'],[demo.student_no,demo.name]]){
    await input.fill(key)
    const option=page.locator('.leaderOpt:visible').filter({hasText:name})
    await option.first().waitFor()
    assert.equal(await option.count(),1)
    await option.first().click()
    await input.press('Escape')
    assert.match(await page.locator('.leaderPicker').innerText(),new RegExp(name))
  }
  for(const [district,lat,lng] of [['紫霄西区',25.504771,119.045632],['紫霄中区',25.507025,119.057775],['紫霄东区',25.509853,119.061967]]){
    await page.locator('.feQuickBtn').filter({hasText:district}).click()
    const point=wgs84ToGcj02(Number(await page.locator('#fence-0-lat input').inputValue()),Number(await page.locator('#fence-0-lng input').inputValue()))
    assert(Math.abs(point.lat-lat)<1e-6 && Math.abs(point.lng-lng)<1e-6)
    assert.match(await page.locator('#ed-campus').innerText(),new RegExp(district))
  }
  console.log('PASS leader search, demo student number and three campus presets')
}finally{
  if(headers)await page.request.delete(base+'/api/v1/sessions/current',{headers}).catch(()=>{})
  await browser.close()
}
