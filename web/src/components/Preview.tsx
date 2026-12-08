import { useEffect, useState } from 'react'
import {
  ArrowDownToLine,
  ChevronLeft,
  ChevronRight,
  FileText,
  Info,
  ZoomIn,
  ZoomOut,
  ScanSearch,
} from 'lucide-react'
import { Modal } from './ui/dialog'
import { Button } from './ui/button'
import { Empty } from './files'
import {
  bytes,
  date,
  isArchive,
  kindLabels,
  previewURL,
  type Entry,
} from '../lib/types'
import { api } from '../lib/api'
import { useSpace } from '../lib/context'
export default function Preview({
  file,
  items,
  onClose,
  onChange,
}: {
  file: Entry
  items: Entry[]
  onClose: () => void
  onChange: (f: Entry) => void
}) {
  const { download, live, go, settings } = useSpace()
  const [versions, setVersions] = useState<Entry[]>([])
  const [info, setInfo] = useState(false),
    [scale, setScale] = useState(1),
    [text, setText] = useState(''),
    [meta, setMeta] = useState<Record<string, string>>({})
  const group = items.filter((f) => f.kind === file.kind)
  const index = group.findIndex((f) => f.id === file.id)
  function shift(n: number) {
    if (group.length > 1)
      onChange(group[(index + n + group.length) % group.length])
  }
  useEffect(() => {
    setScale(1)
    setText('')
    setMeta({})
    setVersions([])
    const c = new AbortController()
    if (live)
      api<{
        exif: Record<string, string>
        versions: Entry[]
        thumbnailStatus: string
        aiStatus: string
      }>('files/' + file.id, 'GET', undefined, c.signal)
        .then((v) => {
          const states: Record<string, string> = {
            ready: '已就绪',
            pending: '待处理',
            failed: '处理失败',
            disabled: '未启用',
          }
          setMeta({
            ...(v.thumbnailStatus && { 缩略图: states[v.thumbnailStatus] }),
            ...(v.aiStatus && { 'AI 索引': states[v.aiStatus] }),
            ...(v.exif.taken && { 拍摄时间: v.exif.taken }),
            ...(v.exif.camera && { 相机: v.exif.camera }),
          })
          setVersions(v.versions || [])
        })
        .catch(() => {})
    if (file.kind === 'code' || file.mime.startsWith('text/'))
      fetch(previewURL(file), {
        signal: c.signal,
        headers: { Range: 'bytes=0-65535' },
      })
        .then((r) => r.text())
        .then(setText)
        .catch(() => {})
    return () => c.abort()
  }, [file.id, live])
  useEffect(() => {
    const fn = (e: KeyboardEvent) => {
      if (e.key === 'ArrowRight') shift(1)
      if (e.key === 'ArrowLeft') shift(-1)
    }
    window.addEventListener('keydown', fn)
    return () => window.removeEventListener('keydown', fn)
  })
  return (
    <Modal title={file.name} onClose={onClose} wide>
      <div className={'preview-stage ' + file.kind}>
        {file.kind === 'images' ? (
          <img
            alt={file.name}
            style={{ transform: 'scale(' + scale + ')' }}
            src={previewURL(file)}
          />
        ) : file.kind === 'videos' ? (
          <video controls autoPlay playsInline src={previewURL(file)} />
        ) : file.kind === 'audio' ? (
          <audio controls src={previewURL(file)} />
        ) : file.mime === 'application/pdf' ? (
          <iframe title={file.name} src={previewURL(file)} />
        ) : file.kind === 'code' || file.mime.startsWith('text/') ? (
          <pre>{text || ' '}</pre>
        ) : (
          <Empty icon={FileText} title="此格式可下载后打开" />
        )}
      </div>
      <div className="preview-tools">
        <div className="button-row">
          {group.length > 1 && (
            <>
              <button
                className="icon-btn"
                aria-label="上一个文件"
                onClick={() => shift(-1)}
              >
                <ChevronLeft />
              </button>
              <small>
                {index + 1} / {group.length}
              </small>
              <button
                className="icon-btn"
                aria-label="下一个文件"
                onClick={() => shift(1)}
              >
                <ChevronRight />
              </button>
            </>
          )}
          {file.kind === 'images' && (
            <>
              <button
                className="icon-btn"
                aria-label="缩小"
                onClick={() => setScale(Math.max(0.5, scale - 0.25))}
              >
                <ZoomOut size={18} />
              </button>
              <button
                className="icon-btn"
                aria-label="放大"
                onClick={() => setScale(Math.min(3, scale + 0.25))}
              >
                <ZoomIn size={18} />
              </button>
            </>
          )}
        </div>
        <div className="button-row">
          {settings.ai && file.kind === 'images' && isArchive(file.root) && (
            <button
              className="icon-btn"
              aria-label="搜索相似图片"
              onClick={() => {
                onClose()
                go('search', { similar: file.id })
              }}
            >
              <ScanSearch size={18} />
            </button>
          )}
          <button
            className="icon-btn"
            aria-label="文件详情"
            aria-expanded={info}
            onClick={() => setInfo(!info)}
          >
            <Info size={18} />
          </button>
          <Button size="small" onClick={() => void download([file])}>
            <ArrowDownToLine size={15} />
            下载
          </Button>
        </div>
      </div>
      {info && (
        <dl className="details">
          {Object.entries({
            路径: file.path,
            类型: kindLabels[file.kind],
            大小: bytes(file.size),
            修改时间: date(file.modified),
            ...(file.source === 'mounted'
              ? {}
              : { 'SHA-256': file.hash || '—' }),
            ...meta,
          }).map(([k, v]) => (
            <div key={k}>
              <dt>{k}</dt>
              <dd>{v}</dd>
            </div>
          ))}
        </dl>
      )}
      {info && versions.length > 1 && (
        <div className="versions">
          <h3>同名上传版本</h3>
          {versions.map((v) => (
            <button
              className="text-action"
              key={v.id}
              disabled={v.id === file.id}
              onClick={() => onChange(v)}
            >
              {v.name} · {date(v.modified)} · {bytes(v.size)}
            </button>
          ))}
        </div>
      )}
    </Modal>
  )
}
