import { useEffect, useState, useSyncExternalStore } from 'react'
import {
  ArrowDownToLine,
  ArrowUpFromLine,
  CheckCircle2,
  CloudUpload,
  FolderOpen,
  Pause,
  Play,
  RotateCcw,
  Trash2,
  X,
} from 'lucide-react'
import { useSpace } from '../lib/context'
import { bytes, driveFor, type Upload } from '../lib/types'
import { transfers, type Job } from '../lib/transfers'
import { api, errText } from '../lib/api'
import { Empty } from '../components/files'
import { Button } from '../components/ui/button'
import { Modal } from '../components/ui/dialog'
const states = {
  queued: '等待中',
  running: '传输中',
  paused: '已暂停',
  failed: '失败',
  complete: '已完成',
  skipped: '已跳过',
  source: '需要源文件',
}
function Progress({ percent, name }: { percent: number; name: string }) {
  const value = Math.min(100, Math.max(0, percent))
  return (
    <div
      className="transfer-track"
      role="progressbar"
      aria-label={name}
      aria-valuemin={0}
      aria-valuemax={100}
      aria-valuenow={Math.round(value)}
    >
      <i style={{ transform: 'scaleX(' + value / 100 + ')' }} />
    </div>
  )
}
export default function Transfer() {
  const { page, live, go, pick, notify, revision, settings, overview } =
    useSpace()
  const upload = page === 'uploads',
    direction = upload ? 'upload' : 'download'
  useSyncExternalStore(transfers.subscribe, transfers.snapshot)
  const [remote, setRemote] = useState<Upload[]>([]),
    [filter, setFilter] = useState('all'),
    [cancel, setCancel] = useState<Job | Upload | null>(null)
  useEffect(() => {
    if (!live || !upload) return
    let alive = true
    api<Upload[]>('tasks')
      .then((v) => {
        if (alive) setRemote(v)
      })
      .catch((e) => notify(errText(e)))
    return () => {
      alive = false
    }
  }, [live, upload, revision])
  const jobs = transfers.jobs.filter((j) => j.direction === direction)
  const foreign =
    live && upload
      ? remote.filter((u) => !jobs.some((j) => j.serverId === u.id))
      : []
  const active = jobs.filter((j) => j.status === 'running')
  const finished = (j: Job) => j.status === 'complete' || j.status === 'skipped'
  const run = (op: Promise<unknown>) => void op.catch((e) => notify(errText(e)))
  const clear = async () => {
    for (const j of jobs.filter(finished)) await transfers.remove(j)
    for (const u of foreign.filter((u) =>
      ['completed', 'skipped'].includes(u.status),
    ))
      await api('uploads/' + u.id, 'DELETE')
    setRemote(await api<Upload[]>('tasks').catch(() => []))
  }
  const visible = jobs.filter(
    (j) =>
      filter === 'all' || (filter === 'complete' ? finished(j) : !finished(j)),
  )
  return (
    <div className="page enter">
      <header className="page-heading">
        <div>
          <h1>{upload ? '上传任务' : '下载任务'}</h1>
          <p>管理分块传输、进度与断点续传。</p>
        </div>
        <Button onClick={upload ? pick : () => go('explorer')}>
          {upload ? <CloudUpload size={17} /> : <FolderOpen size={17} />}{' '}
          {upload ? '添加文件' : '选择文件'}
        </Button>
      </header>
      <div className="metric-grid">
        <div>
          <span>正在传输</span>
          <b>
            {active.length +
              foreign.filter((x) => x.status === 'active').length}
          </b>
        </div>
        <div>
          <span>当前速度</span>
          <b>
            {bytes(active.reduce((a, j) => a + j.speed, 0))}
            <small>/s</small>
          </b>
        </div>
        <div>
          <span>并发连接</span>
          <b>
            {active.reduce((n, j) => n + j.connections, 0)}
            <small> / {settings.connections}</small>
          </b>
        </div>
      </div>
      <section className="panel">
        <div className="panel-title">
          <div className="tabs">
            {[
              ['all', '全部'],
              ['active', '未完成'],
              ['complete', '已完成'],
            ].map(([key, text]) => (
              <button
                key={key}
                className={filter === key ? 'active' : ''}
                onClick={() => setFilter(key)}
              >
                {text}
              </button>
            ))}
          </div>
          <button
            className="text-action"
            onClick={() => run(clear())}
            disabled={
              !jobs.some(finished) &&
              !foreign.some((u) => ['completed', 'skipped'].includes(u.status))
            }
          >
            <Trash2 size={14} />
            清除已完成
          </button>
        </div>
        {visible.map((j) => {
          const done = transfers.progress(j),
            pct = j.size
              ? Math.min(100, (done / j.size) * 100)
              : finished(j)
                ? 100
                : 0
          return (
            <div className="transfer-row" key={j.id}>
              <span
                className={'file-thumb ' + (upload ? 'documents' : 'images')}
              >
                {upload ? (
                  <ArrowUpFromLine size={21} />
                ) : (
                  <ArrowDownToLine size={21} />
                )}
              </span>
              <div className="transfer-body">
                <div className="between">
                  <strong>{j.name}</strong>
                  {j.root && (
                    <small>{driveFor(overview.roots, j.root)?.dataPath}</small>
                  )}
                  <small>
                    {states[j.status]} · {pct.toFixed(0)}%
                  </small>
                </div>
                <Progress percent={pct} name={j.name} />
                <div className="transfer-sub">
                  {bytes(done)} / {bytes(j.size)} · {bytes(j.speed)}/s · 平均{' '}
                  {bytes(j.elapsed ? j.done / j.elapsed : 0)}/s ·{' '}
                  {j.parts.length}/{Math.ceil(j.size / j.chunkSize)} 块
                  {j.speed > 0
                    ? ' · 剩余 ' + Math.ceil((j.size - done) / j.speed) + ' 秒'
                    : ''}
                </div>
                {j.error && (
                  <small role="alert" className="error">
                    {j.error}
                  </small>
                )}
              </div>
              <div className="button-row">
                {finished(j) ? (
                  j.direction === 'download' ? (
                    <button
                      className="icon-btn"
                      aria-label="保存到设备"
                      onClick={() => run(transfers.save(j))}
                    >
                      <ArrowDownToLine size={17} />
                    </button>
                  ) : (
                    <CheckCircle2 className="green" size={18} />
                  )
                ) : j.status === 'running' || j.status === 'queued' ? (
                  <button
                    className="icon-btn"
                    aria-label="暂停传输"
                    onClick={() => run(transfers.pause(j))}
                  >
                    <Pause size={16} />
                  </button>
                ) : j.status === 'source' ? (
                  <label className="btn btn-secondary btn-sm">
                    选择源文件
                    <input
                      type="file"
                      hidden
                      onChange={(e) =>
                        e.target.files?.[0] &&
                        run(transfers.resume(j, e.target.files[0]))
                      }
                    />
                  </label>
                ) : (
                  <button
                    className="icon-btn"
                    aria-label="恢复或重试"
                    onClick={() => run(transfers.resume(j))}
                  >
                    <Play size={16} />
                  </button>
                )}
                {j.error?.includes('同名') && j.serverId && (
                  <button
                    onClick={() =>
                      run(
                        api('uploads/' + j.serverId + '/complete', 'POST', {
                          conflict: 'rename',
                        }).then(() => transfers.resume(j)),
                      )
                    }
                  >
                    重命名
                  </button>
                )}
                <button
                  className="icon-btn"
                  aria-label="移除任务"
                  onClick={() => setCancel(j)}
                >
                  <X size={16} />
                </button>
              </div>
            </div>
          )
        })}
        {foreign
          .filter(
            (u) =>
              filter === 'all' ||
              (filter === 'complete'
                ? ['completed', 'skipped'].includes(u.status)
                : !['completed', 'skipped'].includes(u.status)),
          )
          .map((u) => (
            <div className="transfer-row" key={u.id}>
              <ArrowUpFromLine size={20} />
              <div className="transfer-body">
                <strong>{u.name}</strong>
                {u.root && (
                  <small>{driveFor(overview.roots, u.root)?.dataPath}</small>
                )}
                <Progress
                  percent={(100 * u.done) / (u.size || 1)}
                  name={u.name}
                />
                <small>
                  跨设备任务 · {bytes(u.done)} / {bytes(u.size)} ·{' '}
                  {(
                    {
                      active: '上传中',
                      paused: '已暂停',
                      completed: '已完成',
                      conflict: '文件冲突',
                      skipped: '已跳过',
                    } as Record<string, string>
                  )[u.status] || u.status}
                </small>
              </div>
              {['active', 'paused'].includes(u.status) && (
                <button
                  className="icon-btn"
                  aria-label="切换暂停"
                  onClick={() =>
                    run(
                      api(
                        'uploads/' +
                          u.id +
                          '/' +
                          (u.status === 'paused' ? 'resume' : 'pause'),
                        'POST',
                        {},
                      ),
                    )
                  }
                >
                  {u.status === 'paused' ? (
                    <RotateCcw size={16} />
                  ) : (
                    <Pause size={16} />
                  )}
                </button>
              )}
              <button
                className="icon-btn"
                aria-label="移除跨设备任务"
                onClick={() => setCancel(u)}
              >
                <X size={16} />
              </button>
            </div>
          ))}
        {!visible.length && !foreign.length && (
          <Empty
            icon={upload ? CloudUpload : ArrowDownToLine}
            title={'暂无' + (upload ? '上传' : '下载') + '任务'}
          >
            {upload
              ? '选择多个文件，或将文件拖到页面开始上传。'
              : '在文件管理中选择文件并点击下载。'}
          </Empty>
        )}
      </section>
      {cancel && (
        <Modal title="移除传输任务" onClose={() => setCancel(null)}>
          <p>移除「{cancel.name}」的任务记录与临时分块？</p>
          <div className="dialog-actions">
            <Button variant="secondary" onClick={() => setCancel(null)}>
              保留
            </Button>
            <Button
              variant="danger"
              onClick={() => {
                run(
                  'direction' in cancel
                    ? transfers.remove(cancel)
                    : api('uploads/' + cancel.id, 'DELETE'),
                )
                setCancel(null)
              }}
            >
              移除
            </Button>
          </div>
        </Modal>
      )}
    </div>
  )
}
