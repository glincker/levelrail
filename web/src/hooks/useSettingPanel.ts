import { useEffect, useRef } from 'react'
import { useNavigate, useRouter, useSearch } from '@tanstack/react-router'
import {
  closeUrlDialogSearch,
  openUrlDialogSearch,
  type SearchRecord,
} from '../lib/urlDialog'

export const PANEL_PARAM = 'panel'

// The URL owns the open panel: a deep link survives reload and Back closes it.
export function useSettingPanel() {
  const navigate = useNavigate()
  const router = useRouter()
  const search: SearchRecord = useSearch({ strict: false })
  const raw = search[PANEL_PARAM]
  const panel = typeof raw === 'string' && raw !== '' ? raw : undefined
  const pushed = useRef(false)

  useEffect(() => {
    if (!panel) pushed.current = false
  }, [panel])

  const go = (next: SearchRecord, replace: boolean) => {
    // Each route's validateSearch shapes the params; there is no shared type.
    void navigate({
      to: '.',
      search: next as never,
      replace,
      resetScroll: false,
    })
  }

  return {
    panel,
    open: (id: string) => {
      if (!panel) pushed.current = true
      go(openUrlDialogSearch(search, PANEL_PARAM, id), Boolean(panel))
    },
    close: () => {
      if (pushed.current) {
        pushed.current = false
        router.history.back()
        return
      }
      go(closeUrlDialogSearch(search, PANEL_PARAM), true)
    },
  }
}

// ref: 01f18ff904d7
