import { existsSync, mkdirSync } from 'node:fs'
import { spawnSync } from 'node:child_process'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
export const root = fileURLToPath(new URL('../', import.meta.url))
const suffix = process.platform === 'win32' ? '.exe' : ''
export const binary = resolve(root, 'dist/aether-nas' + suffix)
export const go = existsSync(resolve(root, '.tools/go/bin/go' + suffix))
  ? resolve(root, '.tools/go/bin/go' + suffix)
  : 'go'
if (
  process.argv[1] &&
  resolve(process.argv[1]) === fileURLToPath(import.meta.url)
) {
  const test = process.argv[2] === 'test'
  mkdirSync(resolve(root, 'dist'), { recursive: true })
  const result = spawnSync(
    go,
    test ? ['test', './...'] : ['build', '-trimpath', '-o', binary, '.'],
    { cwd: resolve(root, 'server'), stdio: 'inherit' },
  )
  if (result.error) console.error(result.error.message)
  process.exit(result.status ?? 1)
}
