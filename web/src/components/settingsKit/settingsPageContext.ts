import { createContext, useContext } from 'react'

export interface SectionAttention {
  /** A few words on what is wrong. */
  label: string
  fixLabel?: string
  onFix?: () => void
}

export interface SectionEntry {
  id: string
  title: string
  keywords: string
  attention?: SectionAttention
}

export interface PageLabels {
  linkCopied: string
  copyLink: (title: string) => string
  pin: (title: string) => string
  unpin: (title: string) => string
}

interface PageState {
  labels: PageLabels
  sections: SectionEntry[]
  register: (entry: SectionEntry) => () => void
  query: string
  setQuery: (q: string) => void
  pinned: readonly string[]
  togglePin: (id: string) => void
  /** Bumped per id to ask a section to open and scroll into view. */
  reveal: (id: string) => void
  revealed: { id: string; n: number } | null
}

export const PageContext = createContext<PageState | null>(null)

export function useSettingsPage(): PageState | null {
  return useContext(PageContext)
}

export function matchesQuery(entry: SectionEntry, query: string): boolean {
  const q = query.trim().toLowerCase()
  if (!q) return true
  return `${entry.title} ${entry.keywords}`.toLowerCase().includes(q)
}

// ref: a0e9319020a6
