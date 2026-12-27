import { createContext } from 'react'
import type { NoticeSpec } from './bannerRegistry'

type Notices = ReadonlyMap<string, NoticeSpec>

export interface NoticeStore {
  set: (id: string, spec: NoticeSpec) => void
  remove: (id: string) => void
  subscribe: (listener: () => void) => () => void
  get: () => Notices
}

export function createNoticeStore(): NoticeStore {
  let notices: Notices = new Map()
  const listeners = new Set<() => void>()
  const commit = (next: Notices) => {
    notices = next
    listeners.forEach((l) => l())
  }
  return {
    set: (id, spec) => commit(new Map(notices).set(id, spec)),
    remove: (id) => {
      if (!notices.has(id)) return
      const next = new Map(notices)
      next.delete(id)
      commit(next)
    },
    subscribe: (listener) => {
      listeners.add(listener)
      return () => listeners.delete(listener)
    },
    get: () => notices,
  }
}

export const NoticeContext = createContext<NoticeStore | null>(null)

// ref: df0e2f7509b7
