import type { DatabaseSession } from '../../../queries/databaseSessions'

export function sessionOwner(s: DatabaseSession): string {
  return s.levelrail_app || s.application || s.user || String(s.pid)
}

export function sessionAge(s: DatabaseSession): string {
  const sec = s.transaction_seconds || s.state_seconds
  if (sec >= 3600)
    return `${Math.floor(sec / 3600)}h ${Math.floor((sec % 3600) / 60)}m`
  if (sec >= 60) return `${Math.floor(sec / 60)}m ${sec % 60}s`
  return `${sec}s`
}

// ref: 546931c91a24
