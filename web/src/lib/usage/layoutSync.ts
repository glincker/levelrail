// Server wins on load; local-only choices from before upload once. Edits are
// written once per burst.
import { putLayout, type ServerLayout } from '@/queries/layout'
import { readLocalDoc, writeLocalDoc } from './layoutDoc'
import { readRaw, setSyncListener, writeRaw } from './localStore'

// Which account the local keys belong to, so a shared browser never uploads
// one person's layout into another's account.
const OWNER_KEY = 'shell.layout.owner'
const DEFAULT_DEBOUNCE_MS = 800

function debounceMs(
  raw: unknown = import.meta.env.VITE_LAYOUT_SYNC_DEBOUNCE_MS,
) {
  const n = Number(raw)
  return Number.isFinite(n) && n >= 0 && raw ? n : DEFAULT_DEBOUNCE_MS
}

const push = () => {
  void putLayout(readLocalDoc() ?? { v: 1 }).catch(() => undefined)
}

export function startLayoutSync(server: ServerLayout, username: string) {
  if (!server.available) return () => undefined
  const owner = readRaw(OWNER_KEY)
  const foreign = owner !== null && owner !== username
  if (server.layout) writeLocalDoc(server.layout)
  else if (foreign) writeLocalDoc(undefined)
  else if (readLocalDoc()) push()
  writeRaw(OWNER_KEY, username)

  let timer: ReturnType<typeof setTimeout> | undefined
  setSyncListener(() => {
    clearTimeout(timer)
    timer = setTimeout(push, debounceMs())
  })
  return () => {
    setSyncListener(null)
    if (timer !== undefined) {
      clearTimeout(timer)
      push()
    }
  }
}

// ref: 0c2bf93e1b07
