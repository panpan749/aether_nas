import { sha256 } from '@noble/hashes/sha2.js'
import { api, ApiError, errText } from './api'
import { db } from './db'
import {
  defaultSettings,
  downloadURL,
  type Entry,
  type Settings,
  type Upload,
} from './types'
type State =
  | 'queued'
  | 'running'
  | 'paused'
  | 'failed'
  | 'complete'
  | 'skipped'
  | 'source'
export interface Job {
  id: string
  root?: string
  space: string
  direction: 'upload' | 'download'
  name: string
  size: number
  status: State
  done: number
  chunkSize: number
  parts: number[]
  created: number
  serverId?: string
  url?: string
  etag?: string
  revisionTag?: string
  mtime?: number
  error?: string
  elapsed: number
  speed: number
  connections: number
  savePending?: boolean
}
interface Runtime {
  ctrl: AbortController
  active: Map<number, number>
  speed: number
  sampleAt: number
  sampleDone: number
  started: number
  initialElapsed: number
}
const delay = (ms: number) => new Promise((r) => setTimeout(r, ms))
const uid = () =>
  Array.from(crypto.getRandomValues(new Uint8Array(16)), (c) =>
    c.toString(16).padStart(2, '0'),
  ).join('')
const digest = async (data: ArrayBuffer) =>
  Array.from(
    crypto.subtle
      ? new Uint8Array(await crypto.subtle.digest('SHA-256', data))
      : sha256(new Uint8Array(data)),
    (c) => c.toString(16).padStart(2, '0'),
  ).join('')
function sendPart(
  job: Job,
  i: number,
  data: Blob,
  hash: string,
  signal: AbortSignal,
  progress: (n: number) => void,
) {
  return new Promise<number>((resolve, reject) => {
    const xhr = new XMLHttpRequest()
    xhr.open('PUT', '/api/v1/uploads/' + job.serverId + '/chunks/' + i)
    xhr.setRequestHeader('X-Chunk-SHA256', hash)
    xhr.timeout = 120000
    const abort = () => xhr.abort()
    if (signal.aborted) {
      reject(new DOMException('Aborted', 'AbortError'))
      return
    }
    signal.addEventListener('abort', abort, { once: true })
    xhr.upload.onprogress = (e) => progress(e.loaded)
    xhr.onload = () => {
      if (xhr.status >= 200 && xhr.status < 300)
        resolve(Number(xhr.getResponseHeader('X-Aether-Connections')) || 16)
      else {
        let msg = '分块上传失败'
        try {
          msg = JSON.parse(xhr.responseText).error || msg
        } catch {}
        reject(new ApiError(xhr.status, msg))
      }
    }
    xhr.onerror = xhr.ontimeout = () => reject(new Error('网络中断'))
    xhr.onabort = () => reject(new DOMException('Aborted', 'AbortError'))
    xhr.onloadend = () => signal.removeEventListener('abort', abort)
    xhr.send(data)
  })
}
export class Transfers {
  jobs: Job[] = []
  settings: Settings = defaultSettings
  space = 'sample'
  listeners = new Set<() => void>()
  live = new Map<string, Runtime>()
  sources = new Map<string, File>()
  limit = 8
  active = 0
  revision = 0
  notifier: (s: string) => void = () => {}
  epoch = 0
  snapshot = () => this.revision
  subscribe = (f: () => void) => {
    this.listeners.add(f)
    return () => {
      this.listeners.delete(f)
    }
  }
  emit() {
    this.revision++
    for (const f of this.listeners) f()
  }
  async bind(space: string) {
    const epoch = ++this.epoch
    for (const rt of this.live.values()) rt.ctrl.abort()
    this.space = space
    this.jobs = []
    this.emit()
    const records = await db.all<Job>('jobs')
    if (epoch !== this.epoch) return
    this.jobs = records
      .filter((j) => j.space === space)
      .sort((a, b) => b.created - a.created)
    for (const j of this.jobs) {
      if (j.status === 'running') j.status = 'queued'
      j.connections = 0
      j.speed = 0
    }
    this.emit()
    this.pump()
  }
  configure(s: Settings) {
    this.settings = s
    this.limit = Math.min(Math.max(1, this.limit), s.connections)
    this.pump()
  }
  async persist(j: Job) {
    await db.put('jobs', j.id, { ...j, parts: [...j.parts] })
    this.emit()
  }
  async addUpload(file: File, root: string) {
    const j = this.newJob(file.name, file.size, 'upload')
    j.root = root
    j.mtime = file.lastModified
    this.sources.set(j.id, file)
    try {
      await db.put('sources', j.id, file)
    } catch {
      this.notifier('浏览器剩余空间不足，重新打开后需重新选择源文件')
    }
    await this.add(j)
  }
  async addDownload(f: Entry) {
    const j = this.newJob(f.name, f.size, 'download')
    j.url = downloadURL(f)
    j.etag = f.hash ? '"' + f.hash + '"' : undefined
    j.revisionTag = f.etag
    await this.add(j)
  }
  newJob(name: string, size: number, direction: Job['direction']): Job {
    return {
      id: uid(),
      space: this.space,
      direction,
      name,
      size,
      status: 'queued',
      done: 0,
      chunkSize: this.settings.chunkMB * 1048576,
      parts: [],
      created: Date.now(),
      connections: 0,
      speed: 0,
      elapsed: 0,
    }
  }
  async add(j: Job) {
    this.jobs.unshift(j)
    await this.persist(j)
    this.pump()
  }
  pump() {
    for (const j of this.jobs) {
      if (this.live.size >= this.settings.parallel) break
      if (j.status === 'queued' && !this.live.has(j.id)) void this.work(j)
    }
  }
  connectionLimit() {
    const { connection } = navigator as Navigator & {
      connection?: { rtt?: number; downlink?: number; saveData?: boolean }
    }
    const constrained =
      connection?.saveData ||
      ((connection?.rtt || 0) > 600 && (connection?.downlink ?? Infinity) < 2)
    return Math.min(this.limit, this.settings.connections, constrained ? 2 : 16)
  }
  partSize(j: Job, i: number) {
    return Math.min(j.chunkSize, j.size - i * j.chunkSize)
  }
  progress(j: Job) {
    const live = this.live.get(j.id)
    return Math.min(
      j.size,
      j.done +
        (live ? [...live.active.values()].reduce((a, b) => a + b, 0) : 0),
    )
  }
  async work(j: Job) {
    const rt: Runtime = {
      ctrl: new AbortController(),
      active: new Map(),
      sampleAt: performance.now(),
      sampleDone: j.done,
      started: Date.now(),
      initialElapsed: j.elapsed,
      speed: 0,
    }
    this.live.set(j.id, rt)
    j.status = 'running'
    j.error = undefined
    this.emit()
    const signal = rt.ctrl.signal
    const update = () => {
      const now = performance.now(),
        dt = (now - rt.sampleAt) / 1000,
        done = this.progress(j)
      if (dt >= 0.5) {
        j.speed = Math.max(0, (done - rt.sampleDone) / dt)
        rt.sampleDone = done
        rt.sampleAt = now
      }
      j.elapsed = rt.initialElapsed + (Date.now() - rt.started) / 1000
      this.emit()
    }
    const timer = setInterval(update, 500)
    try {
      let file: File | undefined
      if (j.direction === 'upload') {
        file = this.sources.get(j.id) || (await db.get<File>('sources', j.id))
        if (!file) {
          j.status = 'source'
          return
        }
        let u: Upload
        if (!j.serverId) {
          u = await api<Upload>(
            'uploads/init',
            'POST',
            {
              name: j.name,
              size: j.size,
              chunkSize: j.chunkSize,
              root: j.root ?? 'data',
            },
            signal,
          )
          j.serverId = u.id
          await this.persist(j)
        } else {
          u = await api<Upload>(
            'uploads/' + j.serverId + '/status',
            'GET',
            undefined,
            signal,
          )
          if (u.status === 'paused')
            u = await api(
              'uploads/' + j.serverId + '/resume',
              'POST',
              {},
              signal,
            )
        }
        j.root = u.root
        j.chunkSize = u.chunkSize
        j.parts = u.completed
        j.done = u.done
        if (u.status === 'completed' || u.status === 'skipped') {
          j.status = u.status === 'skipped' ? 'skipped' : 'complete'
          return
        }
      }
      const completed = new Set(j.parts)
      const pending = Array.from(
        { length: Math.ceil(j.size / j.chunkSize) },
        (_, i) => i,
      ).filter((i) => !completed.has(i))
      let cursor = 0
      const worker = async () => {
        while (cursor < pending.length && !signal.aborted) {
          while (
            (j.connections >= this.settings.perFile ||
              this.active >= this.connectionLimit()) &&
            !signal.aborted
          )
            await delay(35)
          if (signal.aborted) return
          const i = pending[cursor++]
          if (i === undefined) return
          this.active++
          j.connections++
          rt.active.set(i, 0)
          let allowance = this.settings.connections
          try {
            for (let attempt = 0; ; attempt++) {
              try {
                if (j.direction === 'upload') {
                  const blob = file!.slice(
                    i * j.chunkSize,
                    (i + 1) * j.chunkSize,
                  )
                  const hash = await digest(await blob.arrayBuffer())
                  allowance = await sendPart(j, i, blob, hash, signal, (n) =>
                    rt.active.set(i, n),
                  )
                } else {
                  const start = i * j.chunkSize,
                    end = start + this.partSize(j, i) - 1
                  const headers: Record<string, string> = {
                    Range: 'bytes=' + start + '-' + end,
                  }
                  const version = j.etag || j.revisionTag
                  if (version) headers['If-Range'] = version
                  const response = await fetch(j.url!, { headers, signal })
                  if (
                    version &&
                    response.ok &&
                    response.headers.get('ETag') !== version
                  ) {
                    throw new Error('文件已改变，请重新添加下载任务')
                  }
                  if (response.status !== 206) {
                    if (!(response.ok && start === 0 && end === j.size - 1))
                      throw new ApiError(
                        response.status,
                        '文件已改变或服务器无法分段读取',
                      )
                  }
                  if (
                    response.status === 206 &&
                    !response.headers
                      .get('Content-Range')
                      ?.startsWith('bytes ' + start + '-' + end + '/')
                  )
                    throw new Error('下载范围不匹配')
                  let loaded = 0
                  const stream = response.body?.pipeThrough(
                    new TransformStream<Uint8Array, Uint8Array>({
                      transform(chunk, controller) {
                        loaded += chunk.byteLength
                        rt.active.set(i, loaded)
                        controller.enqueue(chunk)
                      },
                    }),
                  )
                  const blob = stream
                    ? await new Response(stream).blob()
                    : await response.blob()
                  if (blob.size !== end - start + 1)
                    throw new Error('分块长度错误')
                  await db.put('parts', j.id + ':' + i, blob)
                }
                break
              } catch (e) {
                if (
                  signal.aborted ||
                  attempt >= 3 ||
                  (e instanceof ApiError && e.status < 500 && e.status !== 429)
                )
                  throw e
                this.limit = Math.max(1, Math.floor(this.limit / 2))
                rt.active.set(i, 0)
                await delay(350 * 2 ** attempt)
              }
            }
            j.parts.push(i)
            j.done += this.partSize(j, i)
            this.limit = Math.min(
              this.settings.connections,
              allowance,
              this.limit + 1,
            )
            await this.persist(j)
          } finally {
            rt.active.delete(i)
            j.connections--
            this.active--
          }
        }
      }
      const results = await Promise.allSettled(
        Array.from({ length: Math.min(8, pending.length) }, () =>
          worker().catch((e) => {
            rt.ctrl.abort(e)
            throw e
          }),
        ),
      )
      const failed = results.find((v) => v.status === 'rejected')
      if (failed?.status === 'rejected')
        throw signal.reason instanceof Error ? signal.reason : failed.reason
      if (signal.aborted) return
      if (j.direction === 'upload') {
        const u = await api<Upload>(
          'uploads/' + j.serverId + '/complete',
          'POST',
          {},
          signal,
        )
        j.status = u.status === 'skipped' ? 'skipped' : 'complete'
        await db.del('sources', j.id)
        this.sources.delete(j.id)
      } else {
        j.savePending = true
        await this.save(j)
        j.status = 'complete'
      }
      this.notifier(j.name + (j.status === 'skipped' ? ' 已跳过' : ' 传输完成'))
    } catch (e) {
      if (j.status === 'running' && this.space === j.space) {
        j.status = 'failed'
        j.error = errText(e)
      }
    } finally {
      clearInterval(timer)
      update()
      j.speed = 0
      j.connections = 0
      this.live.delete(j.id)
      if (this.jobs.includes(j)) await this.persist(j)
      this.pump()
    }
  }
  async save(j: Job) {
    const parts: Blob[] = []
    const verify = j.etag ? sha256.create() : undefined
    for (let i = 0; i < Math.ceil(j.size / j.chunkSize); i++) {
      const b = await db.get<Blob>('parts', j.id + ':' + i)
      if (!b) throw new Error('下载分块缺失')
      if (verify) verify.update(new Uint8Array(await b.arrayBuffer()))
      parts.push(b)
    }
    if (
      verify &&
      Array.from(verify.digest(), (n) => n.toString(16).padStart(2, '0')).join(
        '',
      ) !== j.etag?.replaceAll('"', '')
    ) {
      await db.del('parts', IDBKeyRange.bound(j.id + ':', j.id + ':\uffff'))
      j.parts = []
      j.done = 0
      throw new Error('下载完整性校验失败，请重试')
    }
    const url = URL.createObjectURL(new Blob(parts))
    const a = document.createElement('a')
    a.href = url
    a.download = j.name
    a.click()
    setTimeout(() => URL.revokeObjectURL(url), 30000)
    j.savePending = false
  }
  async pause(j: Job) {
    j.status = 'paused'
    this.live.get(j.id)?.ctrl.abort()
    await this.persist(j)
    if (j.serverId) await api('uploads/' + j.serverId + '/pause', 'POST', {})
  }
  async resume(j: Job, file?: File) {
    if (file) {
      if (
        file.size !== j.size ||
        file.name !== j.name ||
        file.lastModified !== j.mtime
      )
        throw new Error('请选择原始文件')
      this.sources.set(j.id, file)
      await db.put('sources', j.id, file)
    }
    j.status = 'queued'
    j.error = undefined
    await this.persist(j)
    this.pump()
  }
  async remove(j: Job) {
    await this.pauseLocal(j)
    if (j.serverId) await api('uploads/' + j.serverId, 'DELETE')
    this.jobs = this.jobs.filter((x) => x !== j)
    this.sources.delete(j.id)
    await db.del('sources', j.id)
    await db.del('parts', IDBKeyRange.bound(j.id + ':', j.id + ':\uffff'))
    await db.del('jobs', j.id)
    this.emit()
    this.pump()
  }
  async pauseLocal(j: Job) {
    j.status = 'paused'
    this.live.get(j.id)?.ctrl.abort()
    while (this.live.has(j.id)) await delay(30)
  }
}
export const transfers = new Transfers()
