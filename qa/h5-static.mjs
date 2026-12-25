// 为 QA 提供构建版 H5（mini/dist/build/h5）的只读静态服务。
// 由 qa/run.mjs 在 5190 空闲时自启（H5_PORT 可覆盖端口），结束时随 runner 停止；
// 不代理 API：Playwright 脚本通过 page.route 把 /api/v1 请求转发到独立 QA 端口。
import http from 'node:http'
import { readFile, stat } from 'node:fs/promises'
import { dirname, extname, join, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'

const root = resolve(dirname(fileURLToPath(import.meta.url)), '..', 'mini', 'dist', 'build', 'h5')
const port = Number(process.env.H5_PORT || 5190)
const types = {
  '.html': 'text/html; charset=utf-8',
  '.js': 'text/javascript; charset=utf-8',
  '.css': 'text/css; charset=utf-8',
  '.json': 'application/json; charset=utf-8',
  '.png': 'image/png',
  '.jpg': 'image/jpeg',
  '.jpeg': 'image/jpeg',
  '.svg': 'image/svg+xml',
  '.gif': 'image/gif',
  '.woff': 'font/woff',
  '.woff2': 'font/woff2',
  '.ttf': 'font/ttf',
  '.ico': 'image/x-icon',
}
http
  .createServer(async (req, res) => {
    try {
      const u = new URL(req.url, 'http://127.0.0.1')
      let p = decodeURIComponent(u.pathname).replace(/\\/g, '/').replace(/\/+/g, '/')
      if (p === '/' || !/^\/[A-Za-z0-9_\-./]+$/.test(p) || p.includes('..')) p = '/index.html'
      let file = join(root, p)
      try {
        const s = await stat(file)
        if (s.isDirectory()) file = join(file, 'index.html')
      } catch {
        file = join(root, 'index.html')
      }
      const buf = await readFile(file)
      res.writeHead(200, { 'content-type': types[extname(file).toLowerCase()] || 'application/octet-stream', 'cache-control': 'no-store' })
      res.end(buf)
    } catch (e) {
      res.writeHead(500)
      res.end(String(e))
    }
  })
  .listen(port, '127.0.0.1', () => console.log('h5 static on', port, 'root', root))
