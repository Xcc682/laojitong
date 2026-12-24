// 微信开发者工具会监听已导入的目录。让 uni 在旁边构建，成功后再更新原文件，
// 避免清空目录造成模板、脚本不同步，以及丢失本机项目设置。
import { spawnSync } from 'node:child_process'
import { existsSync, mkdirSync, mkdtempSync, readFileSync, readdirSync, rmSync, writeFileSync } from 'node:fs'
import { dirname, join, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'

const root = fileURLToPath(new URL('../', import.meta.url))
const out = resolve(root, process.env.UNI_OUTPUT_DIR || 'dist/build/mp-weixin')
mkdirSync(dirname(out), { recursive: true })
const stage = mkdtempSync(join(dirname(out), '.mp-stage-'))
const files = []
function collect(dir = '') {
  for (const entry of readdirSync(join(stage, dir), { withFileTypes: true })) {
    const name = join(dir, entry.name)
    if (entry.isDirectory()) collect(name)
    else if (entry.isFile() && name !== 'project.private.config.json') files.push(name)
  }
}

try {
  const result = spawnSync(process.execPath, [
    join(root, 'node_modules/@dcloudio/vite-plugin-uni/bin/uni.js'),
    'build', '-p', 'mp-weixin', ...process.argv.slice(2),
  ], { cwd: root, stdio: 'inherit', env: { ...process.env, UNI_OUTPUT_DIR: stage } })
  if (result.error) throw result.error
  if (result.status !== 0) throw Error('小程序编译失败，保留上次构建')
  const app = JSON.parse(readFileSync(join(stage, 'app.json'), 'utf8'))
  for (const page of app.pages) {
    for (const ext of ['js', 'wxml', 'json']) {
      if (!existsSync(join(stage, page + '.' + ext))) throw Error('页面构建不完整 ' + page)
    }
  }
  collect()
  // 先更新逻辑和资源，再更新使用相应字段的模板。
  files.sort((a, b) => Number(a.endsWith('.wxml')) - Number(b.endsWith('.wxml')))
  let changed = 0
  for (const name of files) {
    const target = join(out, name)
    const bytes = readFileSync(join(stage, name))
    if (existsSync(target) && readFileSync(target).equals(bytes)) continue
    mkdirSync(dirname(target), { recursive: true })
    writeFileSync(target, bytes)
    changed++
  }
  for (const name of files) {
    if (!readFileSync(join(out, name)).equals(readFileSync(join(stage, name)))) {
      throw Error('构建文件不一致 ' + name)
    }
  }
  console.log('小程序已同步并校验', files.length, '个文件，更新', changed, '个。请在开发者工具中编译', out)
} finally {
  if (dirname(stage) === dirname(out) && stage.startsWith(join(dirname(out), '.mp-stage-'))) {
    rmSync(stage, { recursive: true, force: true })
  }
}
