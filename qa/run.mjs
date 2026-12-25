// 统一的最小 QA runner：为每个脚本启动全新独立 QA 库与端口（19276–19280），可选启动 5190 静态 H5，
// 运行脚本、收集日志与结果记录，结束时只停止自己启动的 QA 进程与静态服务。
//
// 用法：
//   node qa/run.mjs flow.mjs life
//   node qa/run.mjs signup-review.mjs
//   node qa/run.mjs p0d-wechat.mjs            # 需先以 QA 端口重建 mp-weixin，且开发者工具自动化端口 9426 可用
// 说明：脚本名可省略 qa/ 前缀；额外参数原样传给脚本。环境变量：
//   QA_RUNNER_PORT=19276 强制指定 QA 端口；QA_H5_PORT=5190 静态 H5 端口；QA_NO_H5=1 不启动静态 H5。
import { spawn, spawnSync } from 'node:child_process'
import { existsSync, mkdirSync, openSync, closeSync, readFileSync, writeFileSync, createWriteStream } from 'node:fs'
import net from 'node:net'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..')
const args = process.argv.slice(2)
if (!args.length) {
  console.error('用法：node qa/run.mjs <script.mjs> [脚本参数...]')
  process.exit(2)
}
let script = args.shift()
if (!script.endsWith('.mjs')) script += '.mjs'
if (!script.includes('/') && !script.includes('\\')) script = 'qa/' + script
const scriptPath = path.isAbsolute(script) ? script : path.resolve(root, script)
if (!existsSync(scriptPath)) {
  console.error('脚本不存在：' + scriptPath)
  process.exit(2)
}
const scriptName = path.basename(scriptPath, '.mjs')
const H5_PORT = Number(process.env.QA_H5_PORT || 5190)
const noH5 = process.env.QA_NO_H5 === '1'
const runId = new Date().toISOString().replace(/[-:TZ.]/g, '').slice(0, 14)
const recDir = path.join(root, 'output', 'qa', 'run-records')
const logDir = path.join(root, 'output', 'qa', 'logs')
mkdirSync(recDir, { recursive: true })
mkdirSync(logDir, { recursive: true })
const stamp = () => new Date().toLocaleTimeString('zh-CN', { hour12: false })
const sleep = (ms) => new Promise((r) => setTimeout(r, ms))

function portOpen(port) {
  return new Promise((resolve) => {
    const s = net.connect({ host: '127.0.0.1', port })
    s.once('connect', () => { s.destroy(); resolve(true) })
    s.once('error', () => resolve(false))
    s.setTimeout(700, () => { s.destroy(); resolve(false) })
  })
}
async function pickPort() {
  const forced = process.env.QA_RUNNER_PORT
  if (forced) {
    if (!/^192(7[6-9]|80)$/.test(forced)) throw Error('QA_RUNNER_PORT 必须是 19276–19280')
    if (await portOpen(Number(forced))) throw Error('端口 ' + forced + ' 已被占用')
    return Number(forced)
  }
  for (const p of [19276, 19277, 19278, 19279, 19280]) if (!(await portOpen(p))) return p
  throw Error('19276–19280 均被占用，请先确认没有残留 QA 服务')
}

// 只停止路径与端口匹配的 QA 服务进程，绝不误杀其他进程。
function stopQa(pid, port) {
  if (!pid) return 'no-pid'
  const ps = `$p=Get-CimInstance Win32_Process -Filter "ProcessId=${pid}"; if($p -and $p.ExecutablePath -like '*qa-api-${port}.exe'){ Stop-Process -Id ${pid} -Force; 'stopped' } else { 'skip:' + $p.ExecutablePath }`
  const r = spawnSync('powershell.exe', ['-NoProfile', '-ExecutionPolicy', 'Bypass', '-Command', ps], { encoding: 'utf8', timeout: 30000 })
  return (r.stdout || r.stderr || '').trim()
}

async function main() {
  const t0 = Date.now()
  const port = await pickPort()
  const startLog = path.join(root, '.tools', 'logs', `qa-runner-${port}-${runId}.log`)
  console.log(`[${stamp()}] 启动 QA 服务 端口 ${port}（全新库）...`)
  const fd = openSync(startLog, 'w')
  const st = spawnSync('powershell.exe', ['-NoProfile', '-ExecutionPolicy', 'Bypass', '-File', path.join(root, 'qa', 'start.ps1'), '-Port', String(port), '-RunId', runId], {
    cwd: root,
    stdio: ['ignore', fd, fd],
    timeout: 240000,
  })
  closeSync(fd)
  const startOut = existsSync(startLog) ? readFileSync(startLog, 'utf8') : ''
  const m = startOut.match(/PID (\d+) on 127\.0\.0\.1:(\d+) database (\S+)/)
  if (st.status !== 0 || !m) {
    console.error('QA 服务启动失败：\n' + startOut.slice(-1500))
    process.exit(1)
  }
  const qaPid = Number(m[1])
  const db = m[3]
  console.log(`[${stamp()}] QA 就绪：PID ${qaPid} 端口 ${port} 库 ${db}`)

  // 静态 H5（5190）：已有服务则复用，不重复启动；否则自行启动并在结束时只停自己启动的进程。
  let h5Proc = null
  let h5 = `http://127.0.0.1:${H5_PORT}`
  if (!noH5) {
    if (await portOpen(H5_PORT)) {
      console.log(`[${stamp()}] 复用已监听的静态 H5 ${h5}`)
    } else {
      const h5log = path.join(root, '.tools', 'logs', `qa-h5-static-${H5_PORT}-${runId}.log`)
      const out = openSync(h5log, 'w')
      h5Proc = spawn(process.execPath, [path.join(root, '.tools', 'qa-h5-static-5190.mjs')], {
        cwd: root,
        env: { ...process.env, H5_PORT: String(H5_PORT) },
        stdio: ['ignore', out, out],
        windowsHide: true,
      })
      closeSync(out)
      let up = false
      for (let i = 0; i < 40; i++) {
        await sleep(200)
        if (await portOpen(H5_PORT)) { up = true; break }
      }
      if (!up) {
        console.error('静态 H5 服务启动失败，日志：' + h5log)
        stopQa(qaPid, port)
        if (h5Proc) try { h5Proc.kill() } catch {}
        process.exit(1)
      }
      console.log(`[${stamp()}] 已启动静态 H5 ${h5}（node PID ${h5Proc.pid}）`)
    }
  }

  const logFile = path.join(logDir, `${scriptName}-${runId}-${port}.log`)
  const logStream = createWriteStream(logFile, { encoding: 'utf8' })
  const env = {
    ...process.env,
    QA_PORT: String(port),
    QA_WEB: process.env.QA_WEB || 'http://127.0.0.1:5186/',
    LJT_MINI_URL: process.env.LJT_MINI_URL || `http://127.0.0.1:${H5_PORT}`,
    H5_BASE: process.env.H5_BASE || `http://127.0.0.1:${H5_PORT}`,
  }
  const argsFinal = args.map((a) => String(a).replaceAll('{db}', db).replaceAll('{port}', String(port)))
  console.log(`[${stamp()}] 运行 node ${path.relative(root, scriptPath)} ${argsFinal.join(' ')}`.trim())
  let exitCode = 1
  let spawnError = ''
  try {
    exitCode = await new Promise((resolve) => {
      const child = spawn(process.execPath, [scriptPath, ...argsFinal], { cwd: root, env, stdio: ['ignore', 'pipe', 'pipe'], windowsHide: true })
      child.stdout.on('data', (b) => { process.stdout.write(b); logStream.write(b) })
      child.stderr.on('data', (b) => { process.stderr.write(b); logStream.write(b) })
      child.on('error', (e) => { spawnError = String(e && e.message || e); resolve(1) })
      child.on('close', (code) => resolve(code == null ? 1 : code))
    })
  } finally {
    await new Promise((r) => logStream.end(r))
  }
  const stopped = stopQa(qaPid, port)
  let h5Stopped = 'reused'
  if (h5Proc) {
    try { h5Proc.kill() } catch {}
    h5Stopped = 'killed ' + h5Proc.pid
  }
  const elapsed = ((Date.now() - t0) / 1000).toFixed(1)
  const record = {
    script: scriptName,
    args: argsFinal,
    startedAt: new Date(t0).toISOString(),
    finishedAt: new Date().toISOString(),
    elapsedSeconds: Number(elapsed),
    qaPort: port,
    qaDatabase: db,
    qaPid,
    qaStopped: stopped,
    h5Base: noH5 ? null : h5,
    h5Stopped,
    exitCode,
    spawnError,
    logFile: path.relative(root, logFile).replace(/\\/g, '/'),
    startLog: path.relative(root, startLog).replace(/\\/g, '/'),
    command: `node ${path.relative(root, scriptPath).replace(/\\/g, '/')}${argsFinal.length ? ' ' + argsFinal.join(' ') : ''}`,
  }
  writeFileSync(path.join(recDir, `${scriptName}-${runId}-${port}.json`), JSON.stringify(record, null, 2))
  console.log(`\n[${stamp()}] RUN_RESULT script=${scriptName} exit=${exitCode} port=${port} db=${db} pid=${qaPid} qaStop=${stopped} h5=${h5Stopped} elapsed=${elapsed}s log=${record.logFile}`)
  process.exit(exitCode)
}

main().catch((e) => {
  console.error('runner 失败：' + (e && e.stack || e))
  process.exit(1)
})
