import { useCallback, useEffect, useState } from 'react'
import {
  ArrowDownToLine,
  ChevronRight,
  CloudUpload,
  FolderOpen,
  Grid2X2,
  HardDrive,
  Image,
  List,
  Search,
  Trash2,
  X,
  Check,
  Play,
  MoreHorizontal,
} from 'lucide-react'
import { useSpace } from '../lib/context'
import { api, errText } from '../lib/api'
import { sampleList } from '../lib/sample'
import {
  sizeLabel,
  driveFor,
  isArchive,
  date,
  downloadURL,
  kindLabels,
  labels,
  type Entry,
} from '../lib/types'
import { Button } from '../components/ui/button'
import { Modal } from '../components/ui/dialog'
import { Empty, Thumb } from '../components/files'
export default function Library() {
  const {
    page,
    params,
    go,
    overview,
    live,
    revision,
    open,
    download,
    pick,
    notify,
    refresh,
  } = useSpace()
  const photo = page === 'photos',
    video = page === 'videos'
  const kind = photo
    ? 'images'
    : video
      ? 'videos'
      : page === 'documents'
        ? 'documents'
        : page === 'audio'
          ? 'audio'
          : params.get('kind') || ''
  const root = params.get('root') || overview.roots[0]?.id || '',
    parent = params.get('p') || '.',
    all = params.get('all') === '1'
  const drive = driveFor(overview.roots, root)
  const mounted =
    live && page === 'explorer' && !all && !!root && !isArchive(root)
  const [q, setQ] = useState(params.get('q') || ''),
    [sort, setSort] = useState('modified'),
    [mode, setMode] = useState(photo || video ? 'grid' : 'list'),
    [items, setItems] = useState<Entry[]>([]),
    [total, setTotal] = useState(0),
    [limit, setLimit] = useState(120),
    [loading, setLoading] = useState(true),
    [readError, setReadError] = useState(''),
    [selected, setSelected] = useState<Set<string>>(new Set()),
    [menu, setMenu] = useState<{ file: Entry; x: number; y: number } | null>(
      null,
    ),
    [confirm, setConfirm] = useState<Entry[]>([])
  useEffect(() => {
    setSelected(new Set())
    setLimit(120)
    setQ(params.get('q') || '')
  }, [params.toString(), page])
  useEffect(() => {
    const c = new AbortController()
    const timer = setTimeout(
      () => {
        setLoading(true)
        setReadError('')
        const search = new URLSearchParams({ sort, limit: String(limit) })
        if (kind) search.set('kind', kind)
        if (q) search.set('q', q)
        if (page === 'explorer' && !all && root) {
          search.set('root', root)
          if (mounted || (!kind && !q)) search.set('parent', parent)
        }
        const result = live
          ? (async () => {
              const files: Entry[] = []
              let total = 0
              do {
                search.set('limit', String(Math.min(500, limit - files.length)))
                search.set('offset', String(files.length))
                const batch = await api<{ files: Entry[]; total: number }>(
                  'files?' + search,
                  'GET',
                  undefined,
                  c.signal,
                )
                total = batch.total
                files.push(...batch.files)
                if (!batch.files.length) break
              } while (files.length < Math.min(total, limit))
              return { files, total }
            })()
          : Promise.resolve().then(() => {
              const files = sampleList(all ? '' : root, parent, kind, q, sort)
              return { files: files.slice(0, limit), total: files.length }
            })
        result
          .then((d) => {
            if (!c.signal.aborted) {
              setItems(d.files)
              setTotal(d.total)
              setLoading(false)
            }
          })
          .catch((e) => {
            if (!c.signal.aborted) {
              setReadError(errText(e))
              setLoading(false)
            }
          })
      },
      q ? 160 : 0,
    )
    return () => {
      clearTimeout(timer)
      c.abort()
    }
  }, [page, root, parent, kind, q, sort, revision, live, all, limit, mounted])
  const choose = (f: Entry) =>
    f.kind === 'folder'
      ? go('explorer', { root: f.root, p: f.path })
      : open(f, items)
  const toggle = (id: string) =>
    setSelected((old) => {
      const next = new Set(old)
      if (next.has(id)) next.delete(id)
      else next.add(id)
      return next
    })
  const trash = async () => {
    try {
      for (const f of confirm)
        await api('files/' + f.id + '?confirm=true', 'DELETE')
      setSelected(new Set())
      setConfirm([])
      await refresh()
      notify('已移入回收站')
    } catch (e) {
      notify(errText(e))
    }
  }
  const closeMenu = useCallback(() => setMenu(null), [])
  useEffect(() => {
    if (!menu) return
    window.addEventListener('click', closeMenu)
    const esc = (e: KeyboardEvent) => {
      if (e.key === 'Escape') closeMenu()
    }
    window.addEventListener('keydown', esc)
    return () => {
      window.removeEventListener('click', closeMenu)
      window.removeEventListener('keydown', esc)
    }
  }, [menu])
  function rowProps(f: Entry) {
    return {
      draggable: f.kind !== 'folder',
      onDragStart: (e: React.DragEvent) => {
        e.dataTransfer.setData(
          'DownloadURL',
          f.mime +
            ':' +
            f.name +
            ':' +
            new URL(downloadURL(f), location.origin).href,
        )
      },
      onContextMenu: (e: React.MouseEvent) => {
        e.preventDefault()
        setMenu({
          file: f,
          x: Math.min(e.clientX, innerWidth - 165),
          y: Math.min(e.clientY, innerHeight - 150),
        })
      },
    }
  }
  const chosen = items.filter((f) => selected.has(f.id) && f.kind !== 'folder')
  const grid = (entries: Entry[]) => (
    <div className="file-grid">
      {entries.map((f) => (
        <article
          key={f.id}
          className={'grid-file ' + (selected.has(f.id) ? 'selected' : '')}
          {...rowProps(f)}
        >
          <button className="grid-open" onClick={() => choose(f)}>
            <Thumb file={f} large />
            {f.kind === 'videos' && (
              <i className="play">
                <Play size={20} fill="currentColor" />
              </i>
            )}
            <strong>{f.name}</strong>
            <small>
              {sizeLabel(f.size, f.sizeStatus)} · {date(f.modified)}
            </small>
          </button>
          {f.kind !== 'folder' && (
            <button
              className={'grid-select ' + (selected.has(f.id) ? 'on' : '')}
              aria-label={'选择 ' + f.name}
              onClick={() => toggle(f.id)}
            >
              <Check size={14} />
            </button>
          )}
        </article>
      ))}
    </div>
  )
  return (
    <div className="page enter">
      <header className="page-heading">
        <div>
          <h1>{labels[page]}</h1>
          <p>
            {photo
              ? '按时间浏览照片与拍摄信息。'
              : video
                ? '浏览视频封面，在线播放原始文件。'
                : mounted
                  ? '直接浏览本机目录，文件夹大小在后台统计。'
                  : page === 'explorer'
                    ? '浏览托管目录，预览和管理文件。'
                    : '共 ' + total + ' 个' + labels[page] + '文件'}
          </p>
        </div>
        <Button onClick={pick}>
          <CloudUpload size={17} />
          上传文件
        </Button>
      </header>
      {page === 'explorer' && (
        <div className="mounts">
          {overview.roots.map((rt) => (
            <button
              className={rt.id === drive?.id && !all ? 'active' : ''}
              key={rt.id}
              onClick={() => go('explorer', { root: rt.id })}
            >
              <HardDrive size={16} />
              {rt.name}
            </button>
          ))}
          <button
            className={all ? 'active' : ''}
            onClick={() => go('explorer', { all: '1' })}
          >
            {live && overview.roots.some((rt) => rt.id !== 'data')
              ? '全部归档文件'
              : '全部文件'}
          </button>
        </div>
      )}
      <section className="panel library">
        <div className="library-tools">
          <label className="input-icon">
            <Search size={16} />
            <input
              aria-label="筛选文件"
              value={q}
              onChange={(e) => setQ(e.target.value)}
              placeholder="筛选文件…"
            />
          </label>
          <div className="button-row">
            <select
              aria-label="文件排序"
              value={sort}
              onChange={(e) => setSort(e.target.value)}
            >
              <option value="modified">最近修改</option>
              <option value="name">名称排序</option>
              <option value="size">文件大小</option>
            </select>
            <div className="segmented">
              <button
                aria-label="列表视图"
                aria-pressed={mode === 'list'}
                onClick={() => setMode('list')}
              >
                <List size={17} />
              </button>
              <button
                aria-label="网格视图"
                aria-pressed={mode === 'grid'}
                onClick={() => setMode('grid')}
              >
                <Grid2X2 size={16} />
              </button>
            </div>
          </div>
        </div>
        {page === 'explorer' && drive && !all && !q && (
          <div className="breadcrumbs">
            <button onClick={() => go('explorer', { root: drive.id })}>
              <FolderOpen size={15} />
              {drive.name}
            </button>
            {drive.id !== root && (
              <>
                <span>
                  <ChevronRight size={13} />
                  <button
                    onClick={() =>
                      go('explorer', { root: drive.id, p: 'Aether' })
                    }
                  >
                    Aether
                  </button>
                </span>
                <span>
                  <ChevronRight size={13} />
                  <button onClick={() => go('explorer', { root })}>Data</button>
                </span>
              </>
            )}
            {parent !== '.' &&
              parent.split('/').map((p, i, ps) => (
                <span key={i}>
                  <ChevronRight size={13} />
                  <button
                    onClick={() =>
                      go('explorer', { root, p: ps.slice(0, i + 1).join('/') })
                    }
                  >
                    {p}
                  </button>
                </span>
              ))}
          </div>
        )}
        {selected.size > 0 && (
          <div className="selection">
            <span>已选择 {selected.size} 项</span>
            <button onClick={() => void download(chosen)}>
              <ArrowDownToLine size={15} />
              下载
            </button>
            {live && (
              <button onClick={() => setConfirm(chosen)}>
                <Trash2 size={15} />
                移入回收站
              </button>
            )}
            <button
              aria-label="清除选择"
              onClick={() => setSelected(new Set())}
            >
              <X size={15} />
            </button>
          </div>
        )}
        {readError ? (
          <Empty icon={FolderOpen} title="暂时无法读取目录">
            {readError}
          </Empty>
        ) : live && !overview.roots.length ? (
          <Empty icon={FolderOpen} title="还没有托管目录">
            <button className="text-action" onClick={() => go('storage')}>
              前往存储空间添加目录
            </button>
          </Empty>
        ) : !items.length ? (
          <Empty
            icon={photo ? Image : FolderOpen}
            title={
              loading
                ? '正在读取文件…'
                : q
                  ? '未找到匹配的文件'
                  : '这里还没有文件'
            }
          >
            {!loading &&
              (q
                ? '换一个文件名试试。'
                : mounted
                  ? '这个目录下没有可浏览的文件或文件夹。'
                  : '上传文件或选择其他目录。')}
          </Empty>
        ) : mode === 'grid' ? (
          photo && sort === 'modified' ? (
            Object.entries(groupDates(items)).map(([d, fs]) => (
              <div key={d} className="timeline">
                <h3>{d}</h3>
                {grid(fs)}
              </div>
            ))
          ) : (
            grid(items)
          )
        ) : (
          <div className="list-scroll">
            <table className="file-table">
              <thead>
                <tr>
                  <th>
                    <input
                      aria-label="选择所有文件"
                      type="checkbox"
                      checked={
                        chosen.length > 0 &&
                        chosen.length ===
                          items.filter((f) => f.kind !== 'folder').length
                      }
                      onChange={(e) =>
                        setSelected(
                          e.target.checked
                            ? new Set(
                                items
                                  .filter((f) => f.kind !== 'folder')
                                  .map((f) => f.id),
                              )
                            : new Set(),
                        )
                      }
                    />
                  </th>
                  <th>文件名</th>
                  <th>类型</th>
                  <th>大小</th>
                  <th>修改时间</th>
                  <th />
                </tr>
              </thead>
              <tbody>
                {items.map((f) => (
                  <tr key={f.id} {...rowProps(f)}>
                    <td>
                      {f.kind !== 'folder' && (
                        <input
                          type="checkbox"
                          aria-label={'选择 ' + f.name}
                          checked={selected.has(f.id)}
                          onChange={() => toggle(f.id)}
                        />
                      )}
                    </td>
                    <td>
                      <button className="file-name" onClick={() => choose(f)}>
                        <Thumb file={f} />
                        <b>{f.name}</b>
                      </button>
                    </td>
                    <td>{kindLabels[f.kind]}</td>
                    <td>{sizeLabel(f.size, f.sizeStatus)}</td>
                    <td>{date(f.modified)}</td>
                    <td>
                      <button
                        className="row-action"
                        aria-label={'更多 ' + f.name}
                        onClick={(e) => {
                          e.stopPropagation()
                          setMenu({
                            file: f,
                            x: Math.min(e.clientX, innerWidth - 165),
                            y: Math.min(e.clientY, innerHeight - 150),
                          })
                        }}
                      >
                        <MoreHorizontal size={17} />
                      </button>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
        {total > items.length && (
          <Button
            className="load-more"
            variant="secondary"
            onClick={() => setLimit((x) => x + 120)}
          >
            加载更多（{items.length} / {total}）
          </Button>
        )}
      </section>
      {menu && (
        <div className="context-menu" style={{ top: menu.y, left: menu.x }}>
          <button onClick={() => choose(menu.file)}>
            打开{menu.file.kind === 'folder' ? '目录' : '预览'}
          </button>
          {menu.file.kind !== 'folder' && (
            <>
              <button onClick={() => void download([menu.file])}>
                下载文件
              </button>
              {live && (
                <button onClick={() => setConfirm([menu.file])}>
                  移入回收站
                </button>
              )}
            </>
          )}
        </div>
      )}
      {!!confirm.length && (
        <Modal title="移入回收站" onClose={() => setConfirm([])}>
          <p>
            将所选 {confirm.length} 个文件移入回收站？可以在「自动归档 →
            回收站」恢复。
          </p>
          <div className="dialog-actions">
            <Button variant="secondary" onClick={() => setConfirm([])}>
              取消
            </Button>
            <Button variant="danger" onClick={() => void trash()}>
              确认移入
            </Button>
          </div>
        </Modal>
      )}
    </div>
  )
}
function groupDates(files: Entry[]) {
  const result: Record<string, Entry[]> = {}
  for (const f of files) {
    const d = new Date(f.taken || f.modified).toLocaleDateString('zh-CN', {
      year: 'numeric',
      month: 'long',
      day: 'numeric',
    })
    ;(result[d] ??= []).push(f)
  }
  return result
}
