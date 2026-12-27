import { useEffect, useRef } from 'react'
import { toast } from '@/components/ui/toast'

export type RunLiveState = 'running' | 'failed' | 'done' | 'idle'

const BADGE_ATTR = 'data-run-badge'
const BADGE_COLOR_VAR: Record<Exclude<RunLiveState, 'idle'>, string> = {
  running: '--glinr-accent-solid',
  failed: '--glinr-status-danger-solid',
  done: '--glinr-status-success-solid',
}

function setBadge(state: RunLiveState): void {
  document.querySelector(`link[${BADGE_ATTR}]`)?.remove()
  if (state === 'idle' || state === 'done') return
  const color = getComputedStyle(document.documentElement)
    .getPropertyValue(BADGE_COLOR_VAR[state])
    .trim()
  if (!color) return
  const svg = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 32 32"><circle cx="16" cy="16" r="12" fill="${color}"/></svg>`
  const link = document.createElement('link')
  link.rel = 'icon'
  link.type = 'image/svg+xml'
  link.href = `data:image/svg+xml,${encodeURIComponent(svg)}`
  link.setAttribute(BADGE_ATTR, 'true')
  document.head.appendChild(link)
}

// Only for a tab nobody is looking at: the toast already covers a visible one.
function notifyHidden(title: string, body?: string): void {
  if (!document.hidden || typeof Notification === 'undefined') return
  if (Notification.permission !== 'granted') return
  try {
    const note = new Notification(title, { body })
    note.onclick = () => {
      window.focus()
      note.close()
    }
  } catch {
    // Some mobile browsers only allow notifications from a service worker.
  }
}

let activeLabel = ''

/** The tab title without the running or failed label a live run added. */
export function stripRunPrefix(title: string): string {
  if (!activeLabel || !title.startsWith(activeLabel)) return title
  return title.slice(activeLabel.length).trimStart()
}

// Watches the head because page titles are rewritten while a run is shown.
function prefixTitle(label: string): () => void {
  activeLabel = label
  // startsWith(label), not label plus space: the title getter trims.
  const apply = () => {
    if (!document.title.startsWith(label)) {
      document.title = `${label} ${document.title}`
    }
  }
  apply()
  const observer = new MutationObserver(apply)
  observer.observe(document.head, {
    childList: true,
    subtree: true,
    characterData: true,
  })
  return () => {
    observer.disconnect()
    document.title = stripRunPrefix(document.title)
    activeLabel = ''
  }
}

/** Reflects a run in the tab title and icon, and toasts once when it ends. */
export function useRunLiveFeedback(
  state: RunLiveState,
  labels: {
    running: string
    failed: string
    doneToast: string
    failedToast: string
    /** Names the run in the desktop notification. */
    subject?: string
  },
): void {
  const { running, failed, doneToast, failedToast, subject } = labels
  const prev = useRef<RunLiveState>(state)

  useEffect(() => {
    const label =
      state === 'running' ? running : state === 'failed' ? failed : ''
    const restoreTitle = label ? prefixTitle(label) : undefined
    setBadge(state)
    return () => {
      restoreTitle?.()
      setBadge('idle')
    }
  }, [state, running, failed])

  useEffect(() => {
    if (prev.current === 'running' && state === 'done') {
      toast.add({ title: doneToast, type: 'success' })
      notifyHidden(doneToast, subject)
    }
    if (prev.current === 'running' && state === 'failed') {
      toast.add({ title: failedToast, type: 'error' })
      notifyHidden(failedToast, subject)
    }
    prev.current = state
  }, [state, doneToast, failedToast, subject])
}
