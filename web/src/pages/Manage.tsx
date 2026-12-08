import { useEffect, useState, type FormEvent } from 'react'
import {
  Database,
  FolderPlus,
  HardDrive,
  Layers3,
  LockKeyhole,
  Plug,
  RotateCcw,
  Search,
  Server,
  SlidersHorizontal,
  Sparkles,
  Trash2,
  Unplug,
} from 'lucide-react'
import { useSpace } from '../lib/context'
import { api, errText } from '../lib/api'
import {
  bytes,
  driveFor,
  sizeLabel,
  date,
  thumbURL,
  type Drive,
  type Entry,
  type IndexStatus,
  type LogItem,
  type Settings,
} from '../lib/types'
import { Button } from '../components/ui/button'
import PasswordForm from '../components/PasswordForm'
import { Modal } from '../components/ui/dialog'
import { Empty } from '../components/files'
export function Storage() {
  const { overview, live, connect, notify, refresh, go } = useSpace()
  const [adding, setAdding] = useState(false),
    [removing, setRemoving] = useState<Drive | null>(null),
    [name, setName] = useState(''),
    [path, setPath] = useState(''),
    [authorized, setAuthorized] = useState(false),
    [error, setError] = useState('')
  async function add(e: FormEvent) {
    e.preventDefault()
    try {
      await api('storage', 'POST', { path, name, authorized })
      await refresh()
      setAdding(false)
      setPath('')
      setName('')
      setAuthorized(false)
      notify('目录已添加，可以浏览。文件夹大小正在后台统计。')
    } catch (e) {
      setError(errText(e))
    }
  }
  return (
    <div className="page enter">
      <header className="page-heading">
        <div>
          <h1>存储空间</h1>
          <p>查看磁盘容量并管理已授权的目录。</p>
        </div>
        <Button
          onClick={() => {
            setError('')
            live ? setAdding(true) : connect()
          }}
        >
          <FolderPlus size={17} />
          添加目录
        </Button>
      </header>
      <div className="drive-grid">
        {live && overview.roots.length === 0 && (
          <Empty icon={HardDrive} title="还没有托管目录">
            添加本机文件夹后，即可浏览原文件。网页和手机上传的文件会保存在该文件夹的
            Aether/Data 中。
          </Empty>
        )}
        {overview.roots.map((rt) => {
          const pct = rt.total ? (1 - rt.free / rt.total) * 100 : 0
          return (
            <section className="panel drive" key={rt.id}>
              <div className="between">
                <span className="big-icon">
                  <HardDrive />
                </span>
                <span className="pill">
                  {rt.id === 'data'
                    ? '旧版归档'
                    : live
                      ? '托管目录'
                      : '内置示例'}
                </span>
              </div>
              <h2>{rt.name}</h2>
              <p className="path">{rt.path}</p>
              {rt.dataPath && (
                <p className="path">
                  上传归档{' '}
                  <button
                    className="text-action"
                    title={rt.dataPath}
                    onClick={() => go('explorer', { root: rt.dataRoot! })}
                  >
                    {rt.dataPath}
                  </button>
                </p>
              )}
              {rt.total > 0 && (
                <>
                  <progress value={pct} max={100} />
                  <small>
                    磁盘可用 {bytes(rt.free)}，总计 {bytes(rt.total)}
                  </small>
                </>
              )}
              <dl className="drive-data">
                <div>
                  <dt>文件数量</dt>
                  <dd>
                    {rt.sizeStatus === 'pending'
                      ? '统计中…'
                      : (rt.sizeStatus === 'partial' ? '至少 ' : '') + rt.count}
                  </dd>
                </div>
                <div>
                  <dt>文件占用</dt>
                  <dd>{sizeLabel(rt.bytes, rt.sizeStatus)}</dd>
                </div>
              </dl>
              <div className="between">
                <Button
                  variant="secondary"
                  size="small"
                  onClick={() => go('explorer', { root: rt.id })}
                >
                  浏览目录
                </Button>
                {live && (
                  <button
                    className="text-action"
                    onClick={() => setRemoving(rt)}
                  >
                    取消托管
                  </button>
                )}
              </div>
            </section>
          )
        })}
      </div>
      {adding && (
        <Modal title="授权托管目录" onClose={() => setAdding(false)}>
          <form onSubmit={add} className="form">
            <label>
              目录名称
              <input
                value={name}
                onChange={(e) => setName(e.target.value)}
                placeholder="例如 影像 SSD"
              />
            </label>
            <label>
              服务端绝对路径
              <input
                required
                value={path}
                onChange={(e) => setPath(e.target.value)}
                placeholder="D:\Photos"
              />
            </label>
            <label className="check-label">
              <input
                type="checkbox"
                checked={authorized}
                onChange={(e) => setAuthorized(e.target.checked)}
                required
              />
              允许浏览目录、统计大小，并在其中创建 Aether/Data 用于上传归档
            </label>
            {error && <p className="error">{error}</p>}
            <Button type="submit">授权并添加</Button>
          </form>
        </Modal>
      )}
      {removing && (
        <Modal title="取消托管" onClose={() => setRemoving(null)}>
          <p>
            确定取消托管「{removing.name}」？原文件和上传归档都会保留在磁盘上。
          </p>
          <div className="dialog-actions">
            <Button variant="secondary" onClick={() => setRemoving(null)}>
              返回
            </Button>
            <Button
              onClick={async () => {
                try {
                  await api('storage/' + removing.id, 'DELETE')
                  setRemoving(null)
                  await refresh()
                } catch (e) {
                  notify(errText(e))
                }
              }}
            >
              取消托管
            </Button>
          </div>
        </Modal>
      )}
    </div>
  )
}
export function Organizer() {
  const { live, overview, revision, refresh, notify } = useSpace()
  const [tab, setTab] = useState('organizer'),
    [logs, setLogs] = useState<LogItem[]>([]),
    [choice, setChoice] = useState<LogItem | null>(null)
  useEffect(() => {
    let active = true
    if (live)
      api<LogItem[]>(tab)
        .then((r) => {
          if (active) setLogs(r)
        })
        .catch((e) => notify(errText(e)))
    return () => {
      active = false
    }
  }, [tab, live, revision])
  return (
    <div className="page enter">
      <header className="page-heading">
        <div>
          <h1>自动归档</h1>
          <p>网页和手机上传的文件会按类型归入所选托管目录的 Aether/Data。</p>
        </div>
      </header>
      <section className="panel">
        <div className="panel-title">
          <div className="tabs">
            <button
              className={tab === 'organizer' ? 'active' : ''}
              onClick={() => setTab('organizer')}
            >
              <Layers3 size={16} />
              归档记录
            </button>
            <button
              className={tab === 'trash' ? 'active' : ''}
              onClick={() => setTab('trash')}
            >
              <Trash2 size={16} />
              回收站
            </button>
          </div>
        </div>
        {logs.length ? (
          logs.map((x) => (
            <div className="log-row" key={x.id}>
              <span className="file-thumb documents">
                <Database size={19} />
              </span>
              <div>
                <strong>{x.name}</strong>
                <small>
                  {driveFor(overview.roots, x.root)?.name} /{' '}
                  {x.root?.startsWith('data-') && 'Aether/Data/'}
                  {x.path} · {date(x.created)}
                </small>
              </div>
              <Button
                variant="secondary"
                size="small"
                disabled={x.undone}
                onClick={() => setChoice(x)}
              >
                <RotateCcw size={14} />
                {tab === 'trash' ? '恢复' : x.undone ? '已撤销' : '撤销归档'}
              </Button>
            </div>
          ))
        ) : (
          <Empty
            icon={tab === 'trash' ? Trash2 : Layers3}
            title={tab === 'trash' ? '回收站为空' : '暂无归档记录'}
          />
        )}
      </section>
      {choice && (
        <Modal
          title={tab === 'trash' ? '恢复文件' : '撤销归档'}
          onClose={() => setChoice(null)}
        >
          <p>
            {tab === 'trash' ? '恢复到原来的目录' : '将文件移入 Data/Inbox'}：
            {choice.name}
          </p>
          <div className="dialog-actions">
            <Button variant="secondary" onClick={() => setChoice(null)}>
              取消
            </Button>
            <Button
              onClick={async () => {
                try {
                  await api(
                    tab +
                      '/' +
                      choice.id +
                      '/' +
                      (tab === 'trash' ? 'restore' : 'undo'),
                    'POST',
                    {},
                  )
                  setChoice(null)
                  await refresh()
                  notify('操作完成')
                } catch (e) {
                  notify(errText(e))
                }
              }}
            >
              确认
            </Button>
          </div>
        </Modal>
      )}
    </div>
  )
}
export function SettingsPage() {
  const { settings, setSettings, live, connect, logout, notify, overview } =
    useSpace()
  const [s, set] = useState<Settings>({ ...settings, apiKey: '' }),
    [err, setErr] = useState('')
  useEffect(() => set({ ...settings, apiKey: '' }), [settings])
  const change = <K extends keyof Settings>(k: K, v: Settings[K]) =>
    set((old) => ({ ...old, [k]: v }))
  const num = (
    k:
      | 'parallel'
      | 'perFile'
      | 'connections'
      | 'chunkMB'
      | 'dimension'
      | 'timeout'
      | 'retries',
    label: string,
    min: number,
    max: number,
  ) => (
    <label key={k}>
      {label}
      <input
        type="number"
        min={min}
        max={max}
        required
        value={s[k]}
        onChange={(e) => change(k, Number(e.target.value))}
      />
    </label>
  )
  const save = async (e: FormEvent) => {
    e.preventDefault()
    if (!live) {
      connect()
      return
    }
    setErr('')
    try {
      const next = await api<Settings>('settings', 'PUT', s)
      setSettings(next)
      notify('设置已保存')
    } catch (e) {
      setErr(errText(e))
    }
  }
  return (
    <div className="page enter">
      <header className="page-heading">
        <div>
          <h1>设置</h1>
          <p>配置服务连接、传输并发和图片索引。</p>
        </div>
      </header>
      <div className="panel config">
        <div className="between">
          <div className="form-title">
            <Server size={19} />
            <h2>服务连接</h2>
          </div>
          <Button
            variant="secondary"
            size="small"
            onClick={() => void (live ? logout() : connect())}
          >
            {live ? <Unplug size={14} /> : <Plug size={14} />}{' '}
            {live ? '退出登录' : '登录'}
          </Button>
        </div>
        <p>
          {live
            ? (overview.username || '') + ' · ' + location.origin
            : '当前浏览内置示例空间。连接后可以上传文件并托管目录。'}
        </p>
      </div>
      {live && <PasswordForm />}
      <form onSubmit={save} className="settings-form">
        <section className="panel config">
          <div className="form-title">
            <SlidersHorizontal size={18} />
            <h2>传输与归档</h2>
          </div>
          <div className="form-grid">
            {num('parallel', '同时传输文件数', 1, 8)}
            {num('perFile', '单文件并行分块', 1, 8)}
            {num('connections', '总并发连接上限', 1, 16)}
            {num('chunkMB', '分块大小（MiB）', 1, 32)}
            <label>
              同名文件
              <select
                value={s.conflict}
                onChange={(e) => change('conflict', e.target.value)}
              >
                <option value="rename">保留两者并重命名</option>
                <option value="skip">跳过新文件</option>
                <option value="manual">等待人工处理</option>
              </select>
            </label>
            <label className="check-label">
              <input
                type="checkbox"
                checked={s.monthDirs}
                onChange={(e) => change('monthDirs', e.target.checked)}
              />
              按年 / 月创建归档子目录
            </label>
          </div>
        </section>
        <section className="panel config">
          <div className="between">
            <div className="form-title">
              <Sparkles size={19} />
              <h2>AI 图片索引</h2>
            </div>
            <label className="switch">
              <input
                type="checkbox"
                aria-label="启用 AI 索引"
                checked={s.ai}
                onChange={(e) => change('ai', e.target.checked)}
              />
              <i />
            </label>
          </div>
          <p>索引范围为各托管目录上传归档中的图片。</p>
          {s.ai && (
            <div className="form-grid">
              <label>
                模型提供方
                <select
                  value={s.provider}
                  onChange={(e) =>
                    set({
                      ...s,
                      provider: e.target.value,
                      endpoint:
                        e.target.value === 'local'
                          ? 'http://127.0.0.1:8790/embed'
                          : '',
                      consent: false,
                      apiKey: '',
                    })
                  }
                >
                  <option value="local">本地 CLIP / SigLIP</option>
                  <option value="remote">远程 Embedding API</option>
                </select>
              </label>
              <label>
                模型名称
                <input
                  value={s.model}
                  onChange={(e) => change('model', e.target.value)}
                  placeholder="模型服务默认值"
                />
              </label>
              <label className="full">
                模型 Endpoint
                <input
                  type="url"
                  required
                  value={s.endpoint}
                  onChange={(e) => change('endpoint', e.target.value)}
                />
              </label>
              {s.provider === 'remote' && (
                <>
                  <label className="full">
                    API Key
                    <input
                      type="password"
                      autoComplete="new-password"
                      placeholder={s.hasKey ? '已保存' : '服务端访问密钥'}
                      value={s.apiKey || ''}
                      onChange={(e) => change('apiKey', e.target.value)}
                    />
                  </label>
                  <label className="check-label full privacy">
                    <input
                      type="checkbox"
                      required
                      checked={s.consent}
                      onChange={(e) => change('consent', e.target.checked)}
                    />
                    我同意将各托管归档内的图片发送到上述第三方服务生成向量。
                  </label>
                </>
              )}
              {num('dimension', '向量维度', 1, 65536)}
              {num('timeout', '请求超时（秒）', 1, 300)}
              {num('retries', '失败重试次数', 0, 5)}
            </div>
          )}
        </section>
        {err && (
          <p className="error" role="alert">
            {err}
          </p>
        )}
        <Button type="submit">保存设置</Button>
      </form>
    </div>
  )
}
export function AISearch() {
  const { live, params, revision, settings, go, open, notify } = useSpace()
  const [query, setQuery] = useState(''),
    [results, setResults] = useState<{ file: Entry; score: number }[]>([]),
    [status, setStatus] = useState<IndexStatus | null>(null),
    [busy, setBusy] = useState(false),
    [searched, setSearched] = useState(false),
    [error, setError] = useState('')
  useEffect(() => {
    if (live)
      api<IndexStatus>('ai/index')
        .then(setStatus)
        .catch((e) => notify(errText(e)))
  }, [revision, live])
  async function search(id?: string) {
    setBusy(true)
    setError('')
    try {
      setResults(
        await api('ai/search', 'POST', id ? { fileId: id } : { query }),
      )
      setSearched(true)
    } catch (e) {
      setError(errText(e))
    } finally {
      setBusy(false)
    }
  }
  useEffect(() => {
    const id = params.get('similar')
    if (live && id) void search(id)
  }, [params.toString(), live])
  const action = async (action: string) => {
    try {
      setStatus(await api('ai/index', 'POST', { action }))
    } catch (e) {
      notify(errText(e))
    }
  }
  return (
    <div className="page enter">
      <header className="page-heading">
        <div>
          <h1>AI 搜索</h1>
          <p>用自然语言查找上传归档中的图片，或从照片预览搜索相似图片。</p>
        </div>
      </header>
      <section className="panel config">
        <div className="form-title">
          <Sparkles size={20} />
          <h2>图片语义搜索</h2>
        </div>
        {live && settings.ai ? (
          <>
            <form
              className="search-form"
              onSubmit={(e) => {
                e.preventDefault()
                void search()
              }}
            >
              <label className="input-icon">
                <Search size={18} />
                <input
                  aria-label="搜索图片"
                  value={query}
                  required
                  onChange={(e) => setQuery(e.target.value)}
                  placeholder="例如 雪山和蓝天…"
                />
              </label>
              <Button disabled={busy}>{busy ? '正在搜索…' : '搜索'}</Button>
            </form>
            <div className="metric-grid mini">
              <div>
                <span>已索引</span>
                <b>{status?.ready || 0}</b>
              </div>
              <div>
                <span>待处理</span>
                <b>{status?.pending || 0}</b>
              </div>
              <div>
                <span>失败</span>
                <b>{status?.failed || 0}</b>
              </div>
            </div>
            <div className="between">
              <small>
                {settings.provider === 'local' ? '本地模型' : '远程模型'} ·{' '}
                {status?.paused
                  ? '已暂停'
                  : (status?.speed || 0).toFixed(2) + ' 张/秒'}
              </small>
              <div className="button-row">
                <Button
                  variant="secondary"
                  size="small"
                  onClick={() =>
                    void action(status?.paused ? 'resume' : 'pause')
                  }
                >
                  {status?.paused ? '恢复索引' : '暂停索引'}
                </Button>
                <Button
                  variant="secondary"
                  size="small"
                  onClick={() => void action('reindex')}
                >
                  重建索引
                </Button>
              </div>
            </div>
            {(status?.error || error) && (
              <p className="error">{error || status?.error}</p>
            )}
          </>
        ) : (
          <div className="ai-off">
            <span className="big-icon">
              <LockKeyhole />
            </span>
            <div>
              <strong>图片索引尚未启用</strong>
              <p>在设置中连接本地模型或配置远程服务。</p>
            </div>
            <Button
              variant="secondary"
              size="small"
              onClick={() => go('settings')}
            >
              打开设置
            </Button>
          </div>
        )}
      </section>
      {searched &&
        (results.length ? (
          <div className="file-grid">
            {results.map(({ file, score }) => (
              <button
                className="grid-file grid-open"
                key={file.id}
                onClick={() =>
                  open(
                    file,
                    results.map((x) => x.file),
                  )
                }
              >
                <img src={thumbURL(file)} alt={file.name} />
                <strong>{file.name}</strong>
                <small>
                  {file.path} · {date(file.taken || file.modified)} · 相似度{' '}
                  {score.toFixed(3)}
                </small>
              </button>
            ))}
          </div>
        ) : (
          <Empty title="没有已索引的匹配图片" />
        ))}
    </div>
  )
}
