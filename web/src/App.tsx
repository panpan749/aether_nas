import {
  useCallback,
  useEffect,
  useRef,
  useState,
  useSyncExternalStore,
} from 'react'
import {
  ArrowDownToLine,
  ArrowRight,
  ArrowUpFromLine,
  Check,
  ChevronRight,
  CloudUpload,
  FileText,
  FolderClosed,
  HardDrive,
  Gauge,
  Image,
  Layers3,
  LayoutDashboard,
  Menu,
  Moon,
  PanelsTopLeft,
  Plug,
  Search,
  Server,
  Settings2,
  Sparkles,
  Sun,
  Video,
  X,
  type LucideIcon,
} from 'lucide-react'
import { api, ApiError, errText } from './lib/api'
import { WorkspaceContext } from './lib/context'
import { sampleOverview, samples } from './lib/sample'
import {
  defaultSettings,
  driveFor,
  isArchive,
  labels,
  type Page,
  type Entry,
  type Overview as Data,
  type Settings,
} from './lib/types'
import { transfers } from './lib/transfers'
import Overview from './pages/Overview'
import Library from './pages/Library'
import Transfer from './pages/Transfer'
import SpeedTest from './pages/SpeedTest'
import { Storage, Organizer, SettingsPage, AISearch } from './pages/Manage'
import Preview from './components/Preview'
import { Modal } from './components/ui/dialog'
import { Button } from './components/ui/button'
import { Thumb } from './components/files'
const groups: { title: string; items: [Page, LucideIcon][] }[] = [
  {
    title: '工作空间',
    items: [
      ['overview', LayoutDashboard],
      ['explorer', FolderClosed],
      ['photos', Image],
      ['videos', Video],
      ['documents', FileText],
      ['search', Sparkles],
    ],
  },
  {
    title: '传输管理',
    items: [
      ['uploads', ArrowUpFromLine],
      ['downloads', ArrowDownToLine],
      ['speedtest', Gauge],
    ],
  },
  {
    title: '系统',
    items: [
      ['storage', HardDrive],
      ['organizer', Layers3],
      ['settings', Settings2],
    ],
  },
]
function route() {
  const [p, q] = location.hash.slice(1).replace(/^\//, '').split('?')
  return {
    page: (Object.keys(labels).includes(p) ? p : 'overview') as Page,
    params: new URLSearchParams(q),
  }
}
export default function App() {
  const [nav, setNav] = useState(route),
    [live, setLive] = useState(false),
    [overview, setOverview] = useState<Data>(sampleOverview),
    [settings, setSettings] = useState<Settings>(defaultSettings),
    [revision, setRevision] = useState(0),
    [mobile, setMobile] = useState(false),
    [theme, setTheme] = useState(
      () => localStorage.getItem('aether-theme') || 'light',
    ),
    [login, setLogin] = useState(false),
    [username, setUsername] = useState(''),
    [password, setPassword] = useState(''),
    [authError, setAuthError] = useState(''),
    [busy, setBusy] = useState(false),
    [search, setSearch] = useState(false),
    [query, setQuery] = useState(''),
    [hits, setHits] = useState<Entry[]>([]),
    [preview, setPreview] = useState<{ file: Entry; items: Entry[] } | null>(
      null,
    ),
    [toast, setToast] = useState(''),
    [pendingUpload, setPendingUpload] = useState<File[] | null>(null),
    [drop, setDrop] = useState(false)
  const fileInput = useRef<HTMLInputElement>(null),
    drag = useRef(0),
    toastTimer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined),
    main = useRef<HTMLElement>(null),
    apiEpoch = useRef(0)
  const notify = useCallback((msg: string) => {
    setToast(msg)
    clearTimeout(toastTimer.current)
    toastTimer.current = setTimeout(() => setToast(''), 3300)
  }, [])
  const go = useCallback((page: Page, params?: Record<string, string>) => {
    const q = new URLSearchParams(params)
    location.hash = '/' + page + (q.size ? '?' + q.toString() : '')
    setMobile(false)
    setSearch(false)
  }, [])
  const refresh = useCallback(async () => {
    const epoch = apiEpoch.current
    const data = await api<Data>('overview')
    if (epoch !== apiEpoch.current) return
    setOverview(data)
    setLive(true)
    setRevision((x) => x + 1)
  }, [])
  const link = async () => {
    setBusy(true)
    setAuthError('')
    try {
      await api('auth', 'POST', { username: username.trim(), password })
      await refresh()
      setLogin(false)
      setPassword('')
      notify('已登录私有云')
    } catch (e) {
      setAuthError(errText(e))
      setLogin(true)
    } finally {
      setBusy(false)
    }
  }
  const logout = async () => {
    setPendingUpload(null)
    try {
      await api('auth', 'DELETE')
      apiEpoch.current++
      setLive(false)
      setOverview(sampleOverview)
      setSettings(defaultSettings)
      setPreview(null)
      setSearch(false)
      go('overview')
      notify('已断开连接')
    } catch (e) {
      notify(errText(e))
    }
  }
  useEffect(() => {
    const onHash = () => {
      setNav(route())
      setMobile(false)
      main.current?.scrollTo(0, 0)
      window.scrollTo(0, 0)
    }
    window.addEventListener('hashchange', onHash)
    if (location.hash.startsWith('#token='))
      history.replaceState(null, '', location.pathname + location.search)
    void refresh().catch((e) => {
      if (e instanceof ApiError && e.status === 401) setLogin(true)
      else notify('服务暂未连接，正在浏览示例文件')
    })
    return () => window.removeEventListener('hashchange', onHash)
  }, [])
  useEffect(() => {
    document.documentElement.dataset.theme = theme
    localStorage.setItem('aether-theme', theme)
  }, [theme])
  useEffect(() => {
    document.title = labels[nav.page] + ' · Aether NAS'
  }, [nav.page])
  useEffect(() => {
    const fn = (e: KeyboardEvent) => {
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'k') {
        e.preventDefault()
        setSearch((v) => !v)
        setQuery('')
      }
      if (e.key === 'Escape') setMobile(false)
    }
    window.addEventListener('keydown', fn)
    return () => window.removeEventListener('keydown', fn)
  }, [])
  useEffect(() => {
    transfers.notifier = notify
    void transfers
      .bind(live ? overview.instance || 'server' : 'sample')
      .catch((e) => notify(errText(e)))
  }, [live, overview.instance])
  useEffect(() => {
    transfers.configure(settings)
  }, [settings])
  useEffect(() => {
    if (!live) return
    let ended = false,
      socket: WebSocket | undefined,
      timer: ReturnType<typeof setTimeout>,
      retry: ReturnType<typeof setTimeout>
    const update = () => {
      if (ended) return
      void refresh().catch((e) => {
        if (e instanceof ApiError && e.status === 401) {
          apiEpoch.current++
          setLive(false)
          setOverview(sampleOverview)
          setSettings(defaultSettings)
          setPreview(null)
          setSearch(false)
          setHits([])
          setPendingUpload(null)
          setLogin(true)
          notify('登录已过期，请重新登录')
        }
      })
    }
    const attach = () => {
      socket = new WebSocket(
        (location.protocol === 'https:' ? 'wss://' : 'ws://') +
          location.host +
          '/api/v1/events',
      )
      socket.onmessage = (e) => {
        let topic = ''
        try {
          topic = JSON.parse(e.data).topic
        } catch {}
        if (topic === 'settings')
          void api<Settings>('settings')
            .then((s) => {
              if (!ended) setSettings(s)
            })
            .catch(() => {})
        clearTimeout(timer)
        timer = setTimeout(update, 160)
      }
      socket.onclose = () => {
        if (!ended)
          retry = setTimeout(() => {
            update()
            attach()
          }, 2200)
      }
    }
    void api<Settings>('settings')
      .then((s) => {
        if (!ended) setSettings(s)
      })
      .catch((e) => notify(errText(e)))
    attach()
    const interval = setInterval(update, 15000)
    return () => {
      ended = true
      clearTimeout(timer)
      clearTimeout(retry)
      clearInterval(interval)
      socket?.close()
    }
  }, [live, refresh])
  useEffect(() => {
    if (!search) return
    const c = new AbortController()
    const timer = setTimeout(() => {
      if (!query) {
        setHits(overview.recent.slice(0, 6))
        return
      }
      const searchParams = new URLSearchParams({ q: query, limit: '8' })
      const activeRoot = nav.params.get('root')
      if (nav.page === 'explorer' && activeRoot && !nav.params.has('all')) {
        searchParams.set('root', activeRoot)
        if (!isArchive(activeRoot))
          searchParams.set('parent', nav.params.get('p') || '.')
      }
      const p = live
        ? api<{ files: Entry[] }>(
            'files?' + searchParams,
            'GET',
            undefined,
            c.signal,
          ).then((r) => r.files)
        : Promise.resolve(
            samples.filter((x) =>
              x.name.toLowerCase().includes(query.toLowerCase()),
            ),
          )
      p.then((fs) => {
        if (!c.signal.aborted) setHits(fs)
      }).catch(() => {})
    }, 100)
    return () => {
      c.abort()
      clearTimeout(timer)
    }
  }, [query, search, live, overview, nav])
  useSyncExternalStore(transfers.subscribe, transfers.snapshot)
  const connect = () => {
    setAuthError('')
    setLogin(true)
    setMobile(false)
  }
  const destinations = overview.roots.filter((drive) => drive.dataRoot)
  function canUpload() {
    if (!live) connect()
    else if (!destinations.length) {
      go('storage')
      notify('请先添加接收上传文件的托管目录')
    } else return true
    return false
  }
  const pick = () => {
    if (canUpload()) fileInput.current?.click()
  }
  const enqueue = async (files: File[], root: string) => {
    setPendingUpload(null)
    try {
      await Promise.all(files.map((file) => transfers.addUpload(file, root)))
      go('uploads')
    } catch (e) {
      notify(errText(e))
    }
  }
  const upload = async (files: File[]) => {
    if (!files.length || !canUpload()) return
    const current =
      nav.page === 'explorer' && !nav.params.has('all')
        ? driveFor(
            overview.roots,
            nav.params.get('root') || overview.roots[0]?.id,
          )
        : undefined
    const target =
      current?.dataRoot ||
      (destinations.length === 1 && destinations[0].dataRoot)
    if (target) await enqueue(files, target)
    else setPendingUpload(files)
  }
  const download = async (files: Entry[]) => {
    try {
      await Promise.all(files.map((f) => transfers.addDownload(f)))
      notify('已添加 ' + files.length + ' 个下载任务')
    } catch (e) {
      notify(errText(e))
    }
  }
  const open = (f: Entry, items: Entry[] = [f]) => {
    setSearch(false)
    if (f.kind === 'folder') {
      go('explorer', { root: f.root, p: f.path })
      return
    }
    setPreview({ file: f, items })
  }
  const page = nav.page
  const switchTheme = () => setTheme(theme === 'light' ? 'dark' : 'light')
  return (
    <WorkspaceContext.Provider
      value={{
        live,
        overview,
        settings,
        page,
        params: nav.params,
        revision,
        go,
        open,
        notify,
        connect,
        pick,
        upload,
        download,
        refresh,
        setSettings,
        logout,
      }}
    >
      <a
        className="skip"
        href="#main-content"
        onClick={(e) => {
          e.preventDefault()
          main.current?.focus()
        }}
      >
        跳至内容
      </a>
      <div
        className="shell"
        onDragEnter={(e) => {
          if (e.dataTransfer.types.includes('Files')) {
            e.preventDefault()
            drag.current++
            setDrop(true)
          }
        }}
        onDragOver={(e) => {
          if (e.dataTransfer.types.includes('Files')) e.preventDefault()
        }}
        onDragLeave={(e) => {
          if (e.dataTransfer.types.includes('Files')) {
            drag.current = Math.max(0, drag.current - 1)
            if (!drag.current) setDrop(false)
          }
        }}
        onDrop={(e) => {
          if (!e.dataTransfer.types.includes('Files')) return
          e.preventDefault()
          drag.current = 0
          setDrop(false)
          void upload([...e.dataTransfer.files])
        }}
      >
        {mobile && (
          <button
            className="nav-scrim"
            aria-label="收起导航"
            onClick={() => setMobile(false)}
          />
        )}
        <aside className={'sidebar ' + (mobile ? 'open' : '')}>
          <button
            className="brand"
            onClick={() => go('overview')}
            aria-label="Aether NAS 主页"
          >
            <img src="/icon.svg" alt="" />
            <span>
              Aether <b>NAS</b>
            </span>
          </button>
          <nav aria-label="主导航">
            {groups.map((g) => (
              <div className="nav-group" key={g.title}>
                <div className="nav-label">{g.title}</div>
                {g.items.map(([p, Icon]) => {
                  const n = transfers.jobs.filter(
                    (j) =>
                      j.direction ===
                        (p === 'uploads' ? 'upload' : 'download') &&
                      j.status === 'running',
                  ).length
                  return (
                    <a
                      key={p}
                      href={'#/' + p}
                      onClick={() => setMobile(false)}
                      aria-current={p === page ? 'page' : undefined}
                      className={'nav-link ' + (p === page ? 'active' : '')}
                    >
                      <Icon size={18} strokeWidth={1.75} />
                      <span>{labels[p]}</span>
                      {(p === 'uploads' || p === 'downloads') && n > 0 && (
                        <b>{n}</b>
                      )}
                    </a>
                  )
                })}
              </div>
            ))}
          </nav>
          <button
            className="sidebar-server"
            onClick={live ? () => go('settings') : connect}
          >
            <span className="server-icon">
              <Server size={20} />
              <i className={live ? 'online' : ''} />
            </span>
            <span>
              <b>{live ? '私有云服务器' : '本地示例空间'}</b>
              <small>{live ? '已连接 · 管理账号' : '登录我的服务器'}</small>
            </span>
            <ChevronRight size={15} />
          </button>
        </aside>
        <div className="workspace">
          <header className="topbar">
            <div className="top-location">
              <button
                className="mobile-menu icon-btn"
                aria-label="展开导航"
                onClick={() => setMobile(true)}
              >
                <Menu size={21} />
              </button>
              <PanelsTopLeft className="desk-icon" size={17} />
              <span>工作空间</span>
              <ChevronRight size={13} />
              <b>{labels[page]}</b>
            </div>
            <div className="top-actions">
              <button
                className="global-search"
                onClick={() => {
                  setSearch(true)
                  setQuery('')
                }}
              >
                <Search size={16} />
                <span>搜索文件…</span>
                <kbd>Ctrl K</kbd>
              </button>
              <button
                className="icon-btn theme-button"
                title="切换主题"
                aria-label="切换主题"
                onClick={switchTheme}
              >
                {theme === 'light' ? <Moon size={18} /> : <Sun size={19} />}
              </button>
              <span className="top-divider" />
              <button
                className="avatar"
                title={live ? '管理员设置' : '连接服务器'}
                aria-label={live ? '管理员设置' : '连接服务器'}
                onClick={live ? () => go('settings') : connect}
              >
                A
              </button>
            </div>
          </header>
          <main id="main-content" ref={main} tabIndex={-1}>
            <div className="page-wrap">
              {page === 'overview' ? (
                <Overview />
              ) : [
                  'explorer',
                  'photos',
                  'videos',
                  'documents',
                  'audio',
                ].includes(page) ? (
                <Library key={page} />
              ) : page === 'uploads' || page === 'downloads' ? (
                <Transfer key={page} />
              ) : page === 'speedtest' ? (
                <SpeedTest />
              ) : page === 'storage' ? (
                <Storage />
              ) : page === 'organizer' ? (
                <Organizer />
              ) : page === 'search' ? (
                <AISearch />
              ) : (
                <SettingsPage />
              )}
            </div>
          </main>
        </div>
        <input
          ref={fileInput}
          type="file"
          multiple
          hidden
          onChange={(e) => {
            void upload(Array.from(e.target.files || []))
            e.target.value = ''
          }}
        />
        {drop && (
          <div className="drag-overlay">
            <div>
              <CloudUpload size={44} />
              <strong>松开以上传文件</strong>
            </div>
          </div>
        )}
        {toast && (
          <div className="toast" role="status">
            <Check size={17} />
            {toast}
            <button aria-label="关闭通知" onClick={() => setToast('')}>
              <X size={14} />
            </button>
          </div>
        )}
        {pendingUpload && (
          <Modal
            title="选择上传目录"
            description={
              pendingUpload.length + ' 个文件将按类型归档到所选目录。'
            }
            onClose={() => setPendingUpload(null)}
          >
            <div className="command-list">
              {destinations.map((d) => (
                <button
                  key={d.id}
                  onClick={() => void enqueue(pendingUpload, d.dataRoot!)}
                >
                  <HardDrive size={20} />
                  <span>
                    <b>{d.name}</b>
                    <small>{d.dataPath}</small>
                  </span>
                  <ArrowRight size={16} />
                </button>
              ))}
            </div>
          </Modal>
        )}
        {login && (
          <Modal
            title="登录私有云"
            onClose={() => {
              setLogin(false)
              setPassword('')
            }}
            description={location.origin}
          >
            <form
              className="form"
              onSubmit={(e) => {
                e.preventDefault()
                void link()
              }}
            >
              <label>
                用户名
                <input
                  required
                  autoComplete="username"
                  value={username}
                  onChange={(e) => setUsername(e.target.value)}
                />
              </label>
              <label>
                密码
                <input
                  required
                  type="password"
                  autoComplete="current-password"
                  value={password}
                  onChange={(e) => setPassword(e.target.value)}
                  placeholder="输入密码"
                />
              </label>
              {authError && (
                <p className="error" role="alert">
                  {authError}
                </p>
              )}
              <Button disabled={busy}>
                <Plug size={15} />
                {busy ? '正在登录…' : '登录'}
              </Button>
            </form>
          </Modal>
        )}
        {search && (
          <Modal title="搜索文件" onClose={() => setSearch(false)}>
            <label className="input-icon command-input">
              <Search size={18} />
              <input
                aria-label="全局搜索"
                autoFocus
                placeholder="输入文件名称…"
                value={query}
                onChange={(e) => setQuery(e.target.value)}
              />
              <kbd>Esc</kbd>
            </label>
            <div className="command-list">
              {hits.map((f) => (
                <button key={f.id} onClick={() => open(f, hits)}>
                  <Thumb file={f} />
                  <span>
                    <b>{f.name}</b>
                    <small>{f.path}</small>
                  </span>
                  <ArrowRight size={14} />
                </button>
              ))}
              {!hits.length && <p className="hint">未找到匹配文件</p>}
            </div>
          </Modal>
        )}
        {preview && (
          <Preview
            file={preview.file}
            items={preview.items}
            onClose={() => setPreview(null)}
            onChange={(file) => setPreview({ ...preview, file })}
          />
        )}
      </div>
    </WorkspaceContext.Provider>
  )
}
