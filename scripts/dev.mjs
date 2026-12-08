import { spawn } from 'node:child_process'
import { resolve } from 'node:path'
import { existsSync } from 'node:fs'
import { go, root } from './go.mjs'
const args = process.argv.slice(2)
const server = spawn(
  go,
  [
    '-C',
    resolve(root, 'server'),
    'run',
    '.',
    '-home',
    resolve(root, '.aether'),
    '-web',
    resolve(root, 'web/dist'),
  ],
  { cwd: root, stdio: 'inherit' },
)
server.on('error', () =>
  console.error('Go 1.25+ 用于私有云服务。Web 可浏览内置示例。'),
)
const vitePath = [
  'node_modules/vite/bin/vite.js',
  'web/node_modules/vite/bin/vite.js',
]
  .map((s) => resolve(root, s))
  .find(existsSync)
if (!vitePath) {
  console.error('请先运行 npm install')
  process.exit(1)
}
const web = spawn(process.execPath, [vitePath, ...args], {
  cwd: resolve(root, 'web'),
  stdio: 'inherit',
})
for (const sig of ['SIGINT', 'SIGTERM'])
  process.on(sig, () => {
    web.kill()
    server.kill()
  })
web.on('exit', (code) => {
  server.kill()
  process.exit(code ?? 0)
})
