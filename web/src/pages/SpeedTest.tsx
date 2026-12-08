import { useEffect, useRef, useState } from 'react'
import { Gauge, Layers3, ArrowDownToLine } from 'lucide-react'
import { Button } from '../components/ui/button'
import { useSpace } from '../lib/context'
import { errText } from '../lib/api'

const sampleBytes = 6 * 1024 * 1024
const rounds = [1, 4] as const

async function measure(
  streams: number,
  controller: AbortController,
  progress: (bytes: number) => void,
) {
  const start = performance.now()
  let received = 0
  let lastUpdate = start
  const length = sampleBytes / streams
  const timeout = setInterval(() => {
    if (performance.now() - lastUpdate >= 90_000) controller.abort('timeout')
  }, 1_000)
  try {
    await Promise.all(
      Array.from({ length: streams }, async (_, i) => {
        const first = i * length
        const last = first + length - 1
        const res = await fetch('/api/v1/speedtest', {
          credentials: 'same-origin',
          cache: 'no-store',
          signal: controller.signal,
          headers: { Range: `bytes=${first}-${last}` },
        })
        if (res.status === 401) throw new Error('登录已过期，请重新登录')
        if (
          res.status !== 206 ||
          !res.body ||
          res.headers.get('Content-Range') !==
            `bytes ${first}-${last}/${sampleBytes}`
        ) {
          throw new Error('服务端未返回预期的测速分段')
        }
        const reader = res.body.getReader()
        let bytes = 0
        try {
          for (;;) {
            const { done, value } = await reader.read()
            if (done) break
            bytes += value.byteLength
            received += value.byteLength
            if (performance.now() - lastUpdate >= 120) {
              progress(received)
              lastUpdate = performance.now()
            }
          }
        } finally {
          reader.releaseLock()
        }
        if (bytes !== length) throw new Error('测速数据未完整接收')
      }),
    )
    return received / ((performance.now() - start) / 1000)
  } finally {
    clearInterval(timeout)
  }
}

export default function SpeedTest() {
  const { live, connect } = useSpace()
  const active = useRef<AbortController | null>(null)
  const [phase, setPhase] = useState<number | null>(null)
  const [bytes, setBytes] = useState(0)
  const [rates, setRates] = useState<number[]>([])
  const [message, setMessage] = useState('')
  useEffect(() => {
    if (!live) {
      setPhase(null)
      setBytes(0)
      setRates([])
      setMessage('')
    }
    return () => {
      active.current?.abort()
      active.current = null
    }
  }, [live])

  async function start() {
    if (!live) {
      connect()
      return
    }
    if (active.current) return
    const controller = new AbortController()
    active.current = controller
    setMessage('')
    setRates([])
    try {
      for (const connections of rounds) {
        setPhase(connections)
        setBytes(0)
        const rate = await measure(connections, controller, (n) => {
          if (active.current === controller) setBytes(n)
        })
        if (active.current !== controller || controller.signal.aborted) return
        setRates((old) => [...old, rate])
      }
      setMessage('测速完成')
    } catch (e) {
      if (active.current === controller) {
        setMessage(
          controller.signal.reason === 'timeout'
            ? '测速超时，可重新测试'
            : controller.signal.aborted
              ? '已取消测速'
              : errText(e),
        )
      }
    } finally {
      controller.abort()
      if (active.current === controller) {
        active.current = null
        setPhase(null)
      }
    }
  }
  return (
    <div className="page enter">
      <header className="page-heading">
        <div>
          <h1>网络测速</h1>
          <p>测量从当前 NAS 下载到这台设备的实际速度。</p>
        </div>
      </header>
      <section className="panel config speed-panel">
        <div className="form-title">
          <Gauge size={21} />
          <h2>下载速度</h2>
        </div>
        <p>先测单连接，再测四并发。每轮 6 MiB，全程约 13 MB 流量。</p>
        <div className="speed-grid">
          {rounds.map((n, i) => {
            const rate = rates[i]
            const running = phase === n
            const Icon = n === 1 ? ArrowDownToLine : Layers3
            return (
              <div
                key={n}
                className={'speed-result' + (running ? ' measuring' : '')}
              >
                <div className="form-title">
                  <Icon size={17} />
                  <h3>{n === 1 ? '单连接' : '四并发'}</h3>
                </div>
                <strong>
                  {rate === undefined ? '—' : ((rate * 8) / 1e6).toFixed(2)}{' '}
                  <small>Mbps</small>
                </strong>
                <span>
                  {rate !== undefined
                    ? (rate / 1e6).toFixed(2) + ' MB/s'
                    : running
                      ? (bytes / 1048576).toFixed(1) + ' / 6 MiB'
                      : '待测'}
                </span>
                <progress
                  aria-label={n === 1 ? '单连接进度' : '四并发进度'}
                  max={sampleBytes}
                  value={rate !== undefined ? sampleBytes : running ? bytes : 0}
                />
              </div>
            )
          })}
        </div>
        <div className="speed-actions">
          {phase === null ? (
            <Button onClick={() => void start()}>
              {!live
                ? '登录后测速'
                : rates.length || message
                  ? '重新测速'
                  : '开始测速'}
            </Button>
          ) : (
            <Button variant="secondary" onClick={() => active.current?.abort()}>
              取消测速
            </Button>
          )}
          <span role="status">
            {phase === null
              ? message
              : phase === 1
                ? '正在测单连接…'
                : '正在测四并发…'}
          </span>
        </div>
      </section>
    </div>
  )
}
