import { createContext, useContext } from 'react'
import { type Entry, type Page, type Overview, type Settings } from './types'
export interface Workspace {
  live: boolean
  overview: Overview
  settings: Settings
  page: Page
  params: URLSearchParams
  revision: number
  go: (page: Page, params?: Record<string, string>) => void
  open: (file: Entry, items?: Entry[]) => void
  notify: (msg: string) => void
  connect: () => void
  pick: () => void
  upload: (files: File[]) => Promise<void>
  download: (files: Entry[]) => Promise<void>
  refresh: () => Promise<void>
  setSettings: (s: Settings) => void
  logout: () => Promise<void>
}
export const WorkspaceContext = createContext<Workspace>(null!)
export const useSpace = () => useContext(WorkspaceContext)
