import { useCallback } from 'react'
import { useTranslation } from 'react-i18next'
import { toastUndo } from '@/components/ui/toast'
import { parsePages, type PinnedPage } from '@/lib/usage/layoutDoc'
import {
  LAYOUT_KEYS,
  readRaw,
  useStoredRaw,
  writeRaw,
} from '@/lib/usage/localStore'

const KEY = LAYOUT_KEYS.pages

function getPinned(): PinnedPage[] {
  try {
    return parsePages(JSON.parse(readRaw(KEY) ?? '[]'))
  } catch {
    return []
  }
}

const setPinned = (pages: PinnedPage[]) => {
  writeRaw(KEY, JSON.stringify(pages))
}

export function usePinnedPages() {
  const { t } = useTranslation('common')
  // Re-renders when pins change here, in another tab or from the account.
  useStoredRaw(KEY)

  const isPinned = useCallback(
    (path: string): boolean => getPinned().some((p) => p.path === path),
    [],
  )

  const pin = useCallback((path: string, title: string) => {
    const pinned = getPinned()
    if (!pinned.some((p) => p.path === path)) {
      setPinned([...pinned, { path, title }])
    }
  }, [])

  const unpin = useCallback((path: string) => {
    setPinned(getPinned().filter((p) => p.path !== path))
  }, [])

  const toggle = useCallback(
    (path: string, title: string) => {
      if (isPinned(path)) {
        unpin(path)
        // Local-only state, so undo simply pins it again.
        toastUndo({
          title: t('undo.pinRemoved'),
          undoLabel: t('undo.action'),
          onCommit: () => undefined,
          onUndo: () => pin(path, title),
        })
      } else {
        pin(path, title)
      }
    },
    [isPinned, pin, unpin, t],
  )

  return {
    pinned: getPinned(),
    isPinned,
    pin,
    unpin,
    toggle,
  }
}
