import type { DatabaseUpgrades, UpgradeTarget } from '@/types/databaseUpgrades'

export type SecurityPatch =
  | { target: UpgradeTarget }
  | { skip: 'active' | 'blocked' | 'none'; detail?: string }

// Same choice as securityTarget in attention_fix_db.go: newest first, never a major.
export function securityPatchTarget(u: DatabaseUpgrades): SecurityPatch {
  if (u.active) return { skip: 'active' }
  if (u.blockers.length > 0) {
    return { skip: 'blocked', detail: u.blockers.join('; ') }
  }
  const target = u.advice.targets.find((t) => t.security && t.kind !== 'major')
  return target ? { target } : { skip: 'none' }
}

// ref: 38fcf889fe28
