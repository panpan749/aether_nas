import {
  ArrowRight,
  ArrowUpRight,
  CloudUpload,
  FolderOpen,
  HardDrive,
  ChevronRight,
  Images,
} from 'lucide-react'
import { useSpace } from '../lib/context'
import {
  colors,
  kindLabels,
  sizeLabel,
  type Kind,
  type Page,
} from '../lib/types'
import { CompactFiles, Empty, FolderArt } from '../components/files'
import { thumbURL } from '../lib/types'
import { samples } from '../lib/sample'
import { useState } from 'react'
const categories: [Kind, Page][] = [
  ['images', 'photos'],
  ['videos', 'videos'],
  ['documents', 'documents'],
  ['audio', 'audio'],
]
export function Distribution() {
  const { overview, go, live } = useSpace()
  const mounts = live && overview.roots.some((r) => r.id !== 'data')
  const items = mounts
    ? overview.roots.map((r, i) => ({
        id: r.id,
        label: r.name,
        bytes: r.bytes,
        status: r.sizeStatus,
        color: colors[categories[i % categories.length][0]],
      }))
    : (overview.counts.some((c) => c.bytes > 0)
        ? overview.counts
        : categories.map(([kind]) => ({ kind, bytes: 0 }))
      ).map((c) => ({
        id: c.kind,
        label: kindLabels[c.kind],
        bytes: c.bytes,
        status: undefined,
        color: colors[c.kind],
      }))
  items.sort((a, b) => b.bytes - a.bytes)
  const total = items.reduce((n, x) => n + x.bytes, 0)
  const totalStatus = items.some((c) => c.status === 'pending')
    ? 'pending'
    : items.some((c) => c.status === 'partial')
      ? 'partial'
      : undefined
  let position = 0
  const gradient = items
    .filter((c) => c.bytes > 0)
    .map((c) => {
      const start = position
      position += (100 * c.bytes) / total
      return (
        c.color +
        ' ' +
        start +
        '% ' +
        Math.max(start, position - 1) +
        '%, var(--panel) ' +
        Math.max(start, position - 1) +
        '% ' +
        position +
        '%'
      )
    })
    .join(', ')
  return (
    <section className="panel distribution">
      <div className="panel-title">
        <h2>存储分布</h2>
        <button
          className="icon-btn small"
          onClick={() => go('storage')}
          aria-label="打开存储空间"
        >
          <ArrowUpRight size={17} />
        </button>
      </div>
      <div className="donut-wrap">
        <div
          className="donut"
          role="img"
          aria-label={'文件总占用 ' + sizeLabel(total, totalStatus)}
          style={{
            background: gradient
              ? 'conic-gradient(from -90deg,' + gradient + ')'
              : 'var(--line)',
          }}
        >
          <div>
            <span>文件占用</span>
            <b>{sizeLabel(total, totalStatus)}</b>
          </div>
        </div>
      </div>
      <div className="legend">
        {items.slice(0, 7).map((c) => (
          <div key={c.id}>
            <i style={{ background: c.color }} />
            <span>{c.label}</span>
            <b>{sizeLabel(c.bytes, c.status)}</b>
          </div>
        ))}
      </div>
      <button className="drive-foot" onClick={() => go('storage')}>
        <HardDrive size={16} />
        <span>
          {live ? overview.roots.length + ' 个托管目录' : '示例文件空间'}
        </span>
        <ChevronRight size={15} />
      </button>
    </section>
  )
}
export default function Overview() {
  const { overview, go, pick, open, live, upload, notify } = useSpace()
  const [importing, setImporting] = useState(false)
  async function importSamples() {
    setImporting(true)
    try {
      const files = await Promise.all(
        samples.map(async (f) => {
          const response = await fetch(f.url!)
          if (!response.ok) throw new Error('示例文件读取失败')
          return new File([await response.blob()], f.name, {
            type: f.mime,
            lastModified: f.modified,
          })
        }),
      )
      await upload(files)
    } catch (e) {
      notify(e instanceof Error ? e.message : '导入失败')
    } finally {
      setImporting(false)
    }
  }
  const cnt = overview.roots.reduce((v, r) => v + r.count, 0)
  return (
    <div className="overview enter">
      <section className="hero">
        <div className="hero-content">
          <div className="hero-status">
            <span /> {live ? '私有云在线' : '示例工作空间'}
          </div>
          <h1>私有云概览</h1>
          <p>
            {live ? '已连接 ' + overview.roots.length + ' 个托管目录，' : ''}
            {overview.roots.some((r) => r.sizeStatus === 'pending')
              ? '正在统计目录大小。'
              : '共 ' + cnt.toLocaleString('zh-CN') + ' 个文件。'}
          </p>
          <div className="hero-actions">
            <button className="hero-upload" onClick={pick}>
              <CloudUpload size={17} />
              上传文件
            </button>
            <button className="hero-explore" onClick={() => go('explorer')}>
              <FolderOpen size={16} />
              浏览文件
              <ArrowRight size={14} />
            </button>
          </div>
        </div>
      </section>
      <section>
        <div className="section-title">
          <h2>快捷访问</h2>
          <button className="text-action" onClick={() => go('explorer')}>
            全部文件
            <ArrowRight size={14} />
          </button>
        </div>
        <div className="category-grid">
          {categories.map(([kind, page]) => {
            const c = overview.counts.find((c) => c.kind === kind)
            return (
              <button
                key={kind}
                className={'category ' + kind}
                onClick={() => go(page)}
              >
                <FolderArt kind={kind} />
                <span>
                  <strong>{kindLabels[kind]}</strong>
                  <small>{c?.count || 0} 个文件</small>
                </span>
                <ChevronRight size={15} />
              </button>
            )
          })}
        </div>
      </section>
      <div className="overview-columns">
        <section className="panel recent">
          <div className="panel-title">
            <h2>最近文件</h2>
            <button
              className="text-action"
              onClick={() => go('explorer', { all: '1' })}
            >
              查看全部
              <ArrowRight size={14} />
            </button>
          </div>
          <CompactFiles items={overview.recent.slice(0, 5)} />
          {live && !overview.recent.length && (
            <button
              className="btn btn-secondary load-more"
              disabled={importing}
              onClick={() =>
                overview.roots.length ? void importSamples() : go('storage')
              }
            >
              {!overview.roots.length
                ? '添加托管目录'
                : importing
                  ? '正在读取示例…'
                  : '导入内置示例文件'}
            </button>
          )}
        </section>
        <Distribution />
      </div>
      <section className="photos-section">
        <div className="section-title">
          <h2>相册速览</h2>
          <button className="text-action" onClick={() => go('photos')}>
            打开相册
            <ArrowRight size={14} />
          </button>
        </div>
        {overview.photos.length ? (
          <div className="photo-strip">
            {overview.photos.map((f) => (
              <button key={f.id} onClick={() => open(f, overview.photos)}>
                <img src={thumbURL(f)} alt={f.name} />
                <span>
                  <Images size={14} />
                  {f.name.replace(/\.[^.]+$/, '')}
                </span>
              </button>
            ))}
          </div>
        ) : (
          <Empty icon={Images} title="相册里还没有照片" />
        )}
      </section>
    </div>
  )
}
