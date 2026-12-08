import {
  FileText,
  Image,
  Film,
  Music2,
  FileArchive,
  Code2,
  File,
  Folder,
  ArrowDownToLine,
  Images,
  FolderOpen,
} from 'lucide-react'
import { useState, type ReactNode } from 'react'
import { bytes, date, thumbURL, type Entry, type Kind } from '../lib/types'
import { useSpace } from '../lib/context'
export const kindIcons = {
  images: Image,
  videos: Film,
  documents: FileText,
  audio: Music2,
  archives: FileArchive,
  code: Code2,
  other: File,
  folder: Folder,
}
export function Thumb({
  file,
  large = false,
}: {
  file: Entry
  large?: boolean
}) {
  const Icon = kindIcons[file.kind]
  const [failed, setFailed] = useState(false)
  return (
    <span className={'file-thumb ' + file.kind + (large ? ' large' : '')}>
      {file.source !== 'mounted' &&
      (file.kind === 'images' || file.kind === 'videos') &&
      !failed ? (
        <img
          src={thumbURL(file)}
          alt=""
          loading="lazy"
          onError={() => setFailed(true)}
        />
      ) : (
        <Icon size={large ? 38 : 20} strokeWidth={1.7} />
      )}
    </span>
  )
}
export function FolderArt({ kind }: { kind: Kind }) {
  const Icon = kind === 'images' ? Images : kindIcons[kind]
  return (
    <span className={'folder-art ' + kind} aria-hidden="true">
      <i className="folder-back" />
      <i className="folder-paper" />
      <i className="folder-front" />
      <Icon className="folder-symbol" strokeWidth={2.1} />
    </span>
  )
}
export function Empty({
  title,
  children,
  icon = FolderOpen,
}: {
  title: string
  children?: ReactNode
  icon?: typeof FolderOpen
}) {
  const Icon = icon
  return (
    <div className="empty">
      <span>
        <Icon size={27} strokeWidth={1.5} />
      </span>
      <strong>{title}</strong>
      {children && <p>{children}</p>}
    </div>
  )
}
export function CompactFiles({ items }: { items: Entry[] }) {
  const { open, download } = useSpace()
  return items.length ? (
    <div className="recent-table">
      <div className="recent-row table-head">
        <span>文件名</span>
        <span>大小</span>
        <span>修改时间</span>
        <span />
      </div>
      {items.map((f) => (
        <div className="recent-row" key={f.id}>
          <button className="file-name" onClick={() => open(f, items)}>
            <Thumb file={f} />
            <span>
              <b>{f.name}</b>
              <small>{f.parent === '.' ? '/' : f.parent}</small>
            </span>
          </button>
          <span className="numeric">{bytes(f.size)}</span>
          <time>{date(f.modified)}</time>
          <button
            className="row-action"
            aria-label={'下载 ' + f.name}
            onClick={() => void download([f])}
          >
            <ArrowDownToLine size={16} />
          </button>
        </div>
      ))}
    </div>
  ) : (
    <Empty title="还没有文件">上传文件后可在这里查看。</Empty>
  )
}
