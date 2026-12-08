import { spawn } from 'node:child_process'
import { existsSync } from 'node:fs'
import { binary, root } from './go.mjs'
if (!existsSync(binary)) {
  console.error('请先运行 npm run build')
  process.exit(1)
}
const p = spawn(binary, process.argv.slice(2), { cwd: root, stdio: 'inherit' })
process.on('SIGINT', () => p.kill())
p.on('exit', (code) => process.exit(code ?? 0))
