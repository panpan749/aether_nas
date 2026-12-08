import { type Entry, type Kind, type Overview, type Count } from './types'
const entries: [string, string, Kind, string, number, string?][] = [
  ['雪山 · 蓝调时刻.webp', 'alpine-dawn.webp', 'images', 'image/webp', 115522],
  ['Aether 使用指南.md', 'quickstart.md', 'documents', 'text/markdown', 672],
  [
    '林间漫游.mp4',
    'lake-film.mp4',
    'videos',
    'video/mp4',
    420924,
    'forest-lake.jpg',
  ],
  ['湖畔晨光.jpg', 'forest-lake.jpg', 'images', 'image/jpeg', 251727],
  ['柔和和弦.mp3', 'soft-chord.mp3', 'audio', 'audio/mpeg', 72768],
  ['沙丘的轮廓.jpg', 'desert-light.jpg', 'images', 'image/jpeg', 121354],
  ['旅行记录.csv', 'field-notes.csv', 'documents', 'text/csv', 159],
]
const parents: Partial<Record<Kind, string>> = {
  images: 'Images',
  videos: 'Videos',
  documents: 'Documents',
  audio: 'Audio',
}
const published = Date.UTC(2026, 11, 8, 1, 30)
export const samples: Entry[] = entries.map(
  ([name, asset, kind, mime, size, cover], i) => ({
    id: 'sample-' + i,
    name,
    root: 'sample',
    path: parents[kind] + '/' + name,
    parent: parents[kind]!,
    kind,
    mime,
    size,
    source: 'sample',
    hash: '',
    modified: published - 3600000 * i,
    created: published - 3600000 * i,
    url: '/media/' + asset,
    cover: cover ? '/media/' + cover : undefined,
  }),
)
const counts: Count[] = Object.entries(parents).map(([kind]) => {
  const items = samples.filter((f) => f.kind === kind)
  return {
    kind: kind as Kind,
    count: items.length,
    bytes: items.reduce((a, f) => a + f.size, 0),
  }
})
const total = counts.reduce((n, x) => n + x.bytes, 0)
export const sampleOverview: Overview = {
  roots: [
    {
      id: 'sample',
      name: '示例空间',
      path: '示例空间',
      total: 0,
      free: 0,
      bytes: total,
      count: samples.length,
    },
  ],
  recent: samples,
  photos: samples.filter((f) => f.kind === 'images'),
  counts,
  started: 0,
}
export function sampleList(
  root: string,
  parent: string,
  kind: string,
  q: string,
  sort: string,
) {
  let results = samples.filter(
    (f) =>
      (!kind || f.kind === kind) &&
      (!q || f.name.toLowerCase().includes(q.toLowerCase())),
  )
  if (root && parent && !q && !kind) {
    if (parent === '.') {
      results = Object.values(parents).map((p) => {
        const files = samples.filter((f) => f.parent === p)
        return {
          ...files[0],
          kind: 'folder' as Kind,
          id: 'sample-folder-' + p,
          name: p!,
          path: p!,
          parent: '.',
          size: files.reduce((n, f) => n + f.size, 0),
          url: undefined,
          cover: undefined,
        }
      })
    } else results = results.filter((f) => f.parent === parent)
  }
  return results.sort((a, b) =>
    sort === 'name'
      ? a.name.localeCompare(b.name, 'zh-CN')
      : sort === 'size'
        ? b.size - a.size
        : b.modified - a.modified,
  )
}
