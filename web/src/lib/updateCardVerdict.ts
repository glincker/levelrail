import type { UpdatePreflight } from '../queries/updates'

function envHours(raw: unknown, fallback: number): number {
  const n = Number(raw)
  return Number.isFinite(n) && n > 0 ? n : fallback
}

// Backups older than this show in a warning style on the dashboard update card.
export const UPDATE_CARD_BACKUP_MAX_AGE_HOURS = envHours(
  import.meta.env.VITE_UPDATE_CARD_BACKUP_MAX_AGE_HOURS,
  24,
)

export type PreflightVerdict =
  | { kind: 'ready' }
  | { kind: 'warnings'; count: number }
  | { kind: 'blocked'; reason: string }

// Reads the server's own verdict: blocked wins, then warn checks are counted.
export function preflightVerdict(p: UpdatePreflight): PreflightVerdict {
  // The server may send null or omit the list; read it as empty.
  const checks = p.checks ?? []
  if (p.blocked || p.verdict === 'no_go') {
    const reason =
      p.blockers?.[0]?.message ||
      checks.find((c) => c.status === 'fail')?.message ||
      ''
    return { kind: 'blocked', reason }
  }
  const count = checks.filter((c) => c.status === 'warn').length
  return count > 0 ? { kind: 'warnings', count } : { kind: 'ready' }
}

export function isBackupStale(
  lastBackupAt: string | undefined,
  now: number = Date.now(),
  maxHours: number = UPDATE_CARD_BACKUP_MAX_AGE_HOURS,
): boolean {
  if (!lastBackupAt) return true
  const at = Date.parse(lastBackupAt)
  if (Number.isNaN(at)) return true
  return now - at > maxHours * 3_600_000
}

// ref: 895d33c00b79
