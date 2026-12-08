import assert from 'node:assert/strict'
import { createHash, randomBytes } from 'node:crypto'
import { once } from 'node:events'
import { existsSync } from 'node:fs'
import { mkdir, mkdtemp, readFile, rm, writeFile } from 'node:fs/promises'
import { tmpdir } from 'node:os'
import { join, resolve, dirname, basename } from 'node:path'
import { spawn } from 'node:child_process'
import { chromium } from 'playwright-core'
import { binary, root } from './go.mjs'

const pause = (ms) => new Promise((r) => setTimeout(r, ms))
const sha = (buffer) => createHash('sha256').update(buffer).digest('hex')
const sandbox = await mkdtemp(join(tmpdir(), 'aether-web-test-'))
const state = join(sandbox, 'state')
const username = 'web-test-user'
const initialPassword = randomBytes(24).toString('hex')
const server = spawn(
  process.env.AETHER_TEST_BINARY || binary,
  [
    '-listen',
    '127.0.0.1:0',
    '-home',
    state,
    '-web',
    resolve(root, process.env.AETHER_TEST_WEB || 'web/dist'),
  ],
  {
    windowsHide: true,
    stdio: ['ignore', 'pipe', 'pipe'],
    env: {
      ...process.env,
      AETHER_INITIAL_USERNAME: username,
      AETHER_INITIAL_PASSWORD: initialPassword,
    },
  },
)
let browser
try {
  const base = await new Promise((ok, no) => {
    let output = ''
    const timer = setTimeout(() => no(new Error('服务端启动超时')), 20000)
    server.stdout.on('data', (chunk) => {
      output += chunk
      const match = output.match(/http:\/\/127\.0\.0\.1:\d+/)
      if (match) {
        clearTimeout(timer)
        ok(match[0])
      }
    })
    server.once('error', (e) => {
      clearTimeout(timer)
      no(e)
    })
    server.once('exit', (code) => {
      clearTimeout(timer)
      no(new Error('服务端退出 ' + code))
    })
  })
  async function authenticate(password) {
    return fetch(base + '/api/v1/auth', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ username, password }),
    })
  }
  const session = await authenticate(initialPassword)
  assert.equal(session.status, 200)
  const cookie = session.headers.get('set-cookie').split(';')[0]
  async function api(route, method = 'GET', data) {
    const res = await fetch(base + '/api/v1/' + route, {
      method,
      headers: {
        Cookie: cookie,
        'Content-Type': 'application/json',
      },
      body: data ? JSON.stringify(data) : undefined,
    })
    assert(res.ok, route + ' HTTP ' + res.status)
    return res.json()
  }
  await api('settings', 'PUT', { ...(await api('settings')), chunkMB: 1 })
  const candidates = [
    process.env.AETHER_CHROME,
    chromium.executablePath(),
    process.env.ProgramFiles &&
      join(process.env.ProgramFiles, 'Google/Chrome/Application/chrome.exe'),
    process.env['ProgramFiles(x86)'] &&
      join(
        process.env['ProgramFiles(x86)'],
        'Microsoft/Edge/Application/msedge.exe',
      ),
  ].filter(Boolean)
  const executablePath = candidates.find(existsSync)
  assert(executablePath, '请用 AETHER_CHROME 指定 Chromium 可执行文件')
  browser = await chromium.launch({ executablePath, headless: true })
  const page = await browser.newPage({
    viewport: { width: 1280, height: 820 },
    acceptDownloads: true,
  })
  const errors = []
  page.on('pageerror', (e) => errors.push(e.message))
  await page.goto(base)
  await page.getByRole('dialog', { name: '登录私有云' }).waitFor()
  await page.keyboard.press('Escape')
  await page.getByRole('heading', { name: '私有云概览' }).waitFor()
  await page.getByRole('button', { name: '照片 3 个文件' }).click()
  await page
    .getByRole('button', { name: /湖畔晨光.jpg/ })
    .first()
    .click()
  await page.getByRole('button', { name: '放大' }).click()
  await page.keyboard.press('Escape')
  await page.setViewportSize({ width: 390, height: 844 })
  await page.getByLabel('展开导航').click()
  await page.getByRole('link', { name: '概览', exact: true }).click()
  assert(
    await page.evaluate(
      () => document.documentElement.scrollWidth <= innerWidth,
    ),
    '移动端横向溢出',
  )
  await page.setViewportSize({ width: 1280, height: 820 })
  await page.getByRole('button', { name: '登录我的服务器' }).click()
  const login = page.getByRole('dialog', { name: '登录私有云' })
  await login.getByLabel('用户名').fill(username)
  await login.getByLabel('密码', { exact: true }).fill(initialPassword)
  await login.getByRole('button', { name: '登录', exact: true }).click()
  await page.getByText('私有云在线', { exact: true }).waitFor()
  await page.getByRole('link', { name: '网络测速' }).click()
  await page.getByRole('button', { name: '开始测速' }).click()
  await page.getByText('测速完成', { exact: true }).waitFor()
  for (const entry of await page
    .locator('.speed-result strong')
    .allTextContents())
    assert(parseFloat(entry) > 0)
  assert.equal(await page.locator('.speed-result strong').count(), 2)
  await page.getByRole('link', { name: '概览', exact: true }).click()
  assert.deepEqual(await api('storage'), [])
  await page.getByRole('button', { name: '添加托管目录' }).click()
  const drives = []
  for (const name of ['工作资料', '照片备份']) {
    const path = join(sandbox, name)
    await mkdir(path)
    await writeFile(join(path, 'original.txt'), 'original')
    await page.getByRole('button', { name: '添加目录', exact: true }).click()
    const dialog = page.getByRole('dialog')
    await dialog.getByLabel('目录名称').fill(name)
    await dialog.getByLabel('服务端绝对路径').fill(path)
    await dialog.getByRole('checkbox').check()
    await dialog.getByRole('button', { name: '授权并添加' }).click()
    await dialog.waitFor({ state: 'hidden' })
    drives.push((await api('storage')).find((d) => d.name === name))
  }
  const files = [
    {
      name: 'mountain.webp',
      mimeType: 'image/webp',
      buffer: await readFile(join(root, 'web/public/media/alpine-dawn.webp')),
    },
    {
      name: 'lake.jpg',
      mimeType: 'image/jpeg',
      buffer: await readFile(join(root, 'web/public/media/forest-lake.jpg')),
    },
    {
      name: 'large.bin',
      mimeType: 'application/octet-stream',
      buffer: Buffer.alloc(12 * 1048576 + 753, 7),
    },
  ]
  let connections = 0,
    peak = 0
  await page.route('**/chunks/*', async (route) => {
    connections++
    peak = Math.max(peak, connections)
    await pause(250)
    try {
      await route.continue()
    } catch {
    } finally {
      connections--
    }
  })
  await page.locator('input[type=file][multiple]').setInputFiles(files)
  await page
    .getByRole('dialog', { name: '选择上传目录' })
    .getByRole('button', { name: /工作资料/ })
    .click()
  const row = page.locator('.transfer-row').filter({ hasText: 'large.bin' })
  let partial
  for (let i = 0; i < 100; i++) {
    partial = (await api('tasks')).find(
      (u) => u.name === 'large.bin' && u.done > 0 && u.done < u.size,
    )
    if (partial) break
    await pause(50)
  }
  assert(partial, '未观察到部分传输')
  await row.getByRole('button', { name: '暂停传输' }).click()
  for (let i = 0; i < 50; i++) {
    if ((await api('uploads/' + partial.id + '/status')).status === 'paused')
      break
    await pause(50)
  }
  assert.equal(
    (await api('uploads/' + partial.id + '/status')).status,
    'paused',
  )
  await page.reload()
  await row.getByRole('button', { name: '恢复或重试' }).click()
  let done = []
  for (let i = 0; i < 150; i++) {
    done = (await api('tasks')).filter((x) => x.status === 'completed')
    if (done.length === 3) break
    await pause(150)
  }
  assert.equal(done.length, 3)
  for (const job of done) {
    assert.equal(job.root, drives[0].dataRoot)
    const original = files.find((f) => f.name === job.name)
    assert.equal(
      sha(await readFile(join(drives[0].dataPath, job.path))),
      sha(original.buffer),
    )
  }
  assert(peak > 1)
  await page.getByRole('link', { name: '文件管理' }).click()
  await page.getByRole('button', { name: '全部归档文件', exact: true }).click()
  for (const f of files.slice(1))
    await page
      .getByRole('checkbox', { name: '选择 ' + f.name, exact: true })
      .check()
  const downloads = []
  page.on('download', (d) => downloads.push(d))
  await page
    .locator('.selection')
    .getByRole('button', { name: '下载', exact: true })
    .click()
  for (let i = 0; i < 100 && downloads.length < 2; i++) await pause(150)
  assert.equal(downloads.length, 2)
  for (const d of downloads) {
    const f = files.find((f) => f.name === d.suggestedFilename())
    assert.equal(sha(await readFile(await d.path())), sha(f.buffer))
  }
  await page.getByRole('button', { name: drives[1].name, exact: true }).click()
  await page.getByText('original.txt', { exact: true }).first().waitFor()
  await page.getByText('Aether', { exact: true }).last().dblclick()
  await page.getByText('Data', { exact: true }).last().dblclick()
  await page
    .locator('.breadcrumbs')
    .getByRole('button', { name: 'Data', exact: true })
    .waitFor()
  const other = Buffer.from('archive on the second drive')
  await page.locator('input[type=file][multiple]').setInputFiles({
    name: 'large.bin',
    mimeType: 'application/octet-stream',
    buffer: other,
  })
  let copy
  for (let i = 0; i < 100 && !copy; i++) {
    copy = (await api('tasks')).find(
      (u) => u.root === drives[1].dataRoot && u.status === 'completed',
    )
    if (!copy) await pause(100)
  }
  assert(copy)
  assert.equal(
    sha(await readFile(join(drives[1].dataPath, copy.path))),
    sha(other),
  )
  assert.equal(
    await readFile(join(drives[1].path, 'original.txt'), 'utf8'),
    'original',
  )
  assert.deepEqual(errors, [])
  await page.getByRole('link', { name: '设置', exact: true }).click()
  await page.getByRole('button', { name: '修改密码', exact: true }).click()
  const change = page.getByRole('dialog', { name: '修改密码' })
  const nextPassword = 'web-acceptance-password'
  await change.getByLabel('当前密码', { exact: true }).fill(initialPassword)
  await change.getByLabel('新密码', { exact: true }).fill(nextPassword)
  await change.getByLabel('确认新密码', { exact: true }).fill(nextPassword)
  await change.getByRole('button', { name: '保存新密码' }).click()
  await change.waitFor({ state: 'hidden' })
  assert.equal((await authenticate(initialPassword)).status, 401)
  assert.equal(
    (await fetch(base + '/api/v1/overview', { headers: { Cookie: cookie } }))
      .status,
    401,
  )
  await page.reload()
  await page.getByRole('button', { name: '退出登录' }).click()
  await page.getByRole('button', { name: '登录我的服务器' }).click()
  await login.getByLabel('用户名').fill(username)
  await login.getByLabel('密码', { exact: true }).fill(nextPassword)
  await login.getByRole('button', { name: '登录', exact: true }).click()
  await page.getByText('私有云在线', { exact: true }).waitFor()
  assert.deepEqual(errors, [])
  console.log(
    'Web 账号登录、改密、旧会话失效、两轮测速通过。上传并行请求峰值 ' +
      peak +
      '，双目录归档、同名上传、刷新续传、两项下载、移动端导航与照片预览均通过。',
  )
} finally {
  await browser?.close()
  if (server.pid && server.exitCode === null && !server.signalCode) {
    const done = once(server, 'exit')
    server.kill()
    await done
  }
  if (
    dirname(resolve(sandbox)) === resolve(tmpdir()) &&
    basename(sandbox).startsWith('aether-web-test-')
  )
    await rm(sandbox, { recursive: true, force: true, maxRetries: 3 })
}
