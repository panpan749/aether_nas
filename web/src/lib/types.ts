export type Kind =
  | 'images'
  | 'videos'
  | 'documents'
  | 'audio'
  | 'archives'
  | 'code'
  | 'other'
  | 'folder'
export type Page =
  | 'overview'
  | 'explorer'
  | 'photos'
  | 'videos'
  | 'documents'
  | 'audio'
  | 'search'
  | 'uploads'
  | 'downloads'
  | 'speedtest'
  | 'storage'
  | 'organizer'
  | 'settings'
export interface Entry {
  id: string
  root: string
  path: string
  parent: string
  name: string
  size: number
  kind: Kind
  mime: string
  modified: number
  created: number
  hash: string
  etag?: string
  sizeStatus?: 'pending' | 'ready' | 'partial'
  taken?: number
  camera?: string
  source: string
  url?: string
  cover?: string
}
export interface Drive {
  id: string
  dataRoot?: string
  dataPath?: string
  name: string
  path: string
  total: number
  free: number
  bytes: number
  count: number
  sizeStatus?: 'pending' | 'ready' | 'partial'
}
export const driveFor = (roots: Drive[], id?: string | null) =>
  roots.find((drive) => drive.id === id || (!!id && drive.dataRoot === id))
export const isArchive = (id: string) => id === 'data' || id.startsWith('data-')
export function sizeLabel(value: number, status?: string) {
  if (status === 'pending') return '统计中…'
  return (status === 'partial' ? '至少 ' : '') + bytes(value)
}
export interface Count {
  kind: Kind
  count: number
  bytes: number
}
export interface Overview {
  roots: Drive[]
  counts: Count[]
  recent: Entry[]
  photos: Entry[]
  started: number
  username?: string
  instance?: string
}
export interface Upload {
  id: string
  root?: string
  name: string
  size: number
  chunkSize: number
  conflict: string
  status: string
  created: number
  completed: number[]
  chunks: number
  done: number
  error?: string
  fileId?: string
}
export interface Settings {
  monthDirs: boolean
  parallel: number
  perFile: number
  connections: number
  chunkMB: number
  conflict: string
  ai: boolean
  paused: boolean
  provider: string
  endpoint: string
  model: string
  dimension: number
  timeout: number
  retries: number
  consent: boolean
  apiKey?: string
  hasKey?: boolean
}
export interface IndexStatus {
  enabled: boolean
  paused: boolean
  ready: number
  pending: number
  failed: number
  speed: number
  provider: string
  error: string
}
export interface LogItem {
  id: string
  root?: string
  name: string
  path: string
  created: number
  undone: boolean
}
export const defaultSettings: Settings = {
  monthDirs: true,
  parallel: 3,
  perFile: 4,
  connections: 8,
  chunkMB: 8,
  conflict: 'rename',
  ai: false,
  paused: false,
  provider: 'local',
  endpoint: 'http://127.0.0.1:8790/embed',
  model: '',
  dimension: 512,
  timeout: 45,
  retries: 2,
  consent: false,
}
export const kindLabels: Record<Kind, string> = {
  images: '照片',
  videos: '视频',
  documents: '文档',
  audio: '音频',
  archives: '压缩包',
  code: '代码',
  other: '其他',
  folder: '文件夹',
}
export const colors: Record<Kind, string> = {
  images: '#567eea',
  videos: '#9571d9',
  documents: '#35a996',
  audio: '#db9860',
  archives: '#dbba63',
  code: '#7893a8',
  other: '#9eaaba',
  folder: '#93a9d6',
}
export const labels: Record<Page, string> = {
  overview: '概览',
  explorer: '文件管理',
  photos: '照片',
  videos: '视频',
  documents: '文档',
  audio: '音频',
  search: 'AI 搜索',
  uploads: '上传任务',
  downloads: '下载任务',
  speedtest: '网络测速',
  storage: '存储空间',
  organizer: '自动归档',
  settings: '设置',
}
export function bytes(v: number) {
  if (!Number.isFinite(v) || v <= 0) return '0 B'
  const i = Math.min(4, Math.floor(Math.log(v) / Math.log(1024)))
  return (
    new Intl.NumberFormat('zh-CN', {
      maximumFractionDigits: i === 0 ? 0 : 1,
    }).format(v / 1024 ** i) +
    ' ' +
    ['B', 'KB', 'MB', 'GB', 'TB'][i]
  )
}
export function date(v: number) {
  return new Intl.DateTimeFormat('zh-CN', {
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
    hour12: false,
  }).format(v)
}
export const previewURL = (f: Entry) =>
  f.url || '/api/v1/files/' + f.id + '/preview'
export const thumbURL = (f: Entry) =>
  f.cover || f.url || '/api/v1/files/' + f.id + '/thumbnail?v=' + f.modified
export const downloadURL = (f: Entry) => f.url || '/api/v1/downloads/' + f.id
