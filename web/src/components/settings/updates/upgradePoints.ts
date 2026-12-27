import type { SelfUpgradeInstall, SelfUpgradePlan } from '@/queries/selfUpgrade'
import type { UpdatePreflight, UpgradeCheck } from '@/queries/updates'
import { upgradeBlockReason } from '../upgradeBlockReason'

export type PointKey = 'safe' | 'restart' | 'backup'

/** Names the plain title under points.blocked and the line under fix.line in the updates catalogue. */
export type BlockerReason =
  | 'docker'
  | 'dockerVersion'
  | 'disk'
  | 'backup'
  | 'schema'
  | 'publishing'
  | 'signature'
  | 'work'
  | 'notes'
  | 'self'
  | 'other'

export type BlockerAction =
  'host' | 'fix' | 'work' | 'backup' | 'disk' | 'recheck'

export interface Blocker {
  id: string
  /** Absent when the whole server is affected, not one of the three points. */
  point?: PointKey
  reason: BlockerReason
  action: BlockerAction
  /** The server's own wording, for checks this page has no copy for. */
  name?: string
  hint?: string
  /** Raw error, shown only behind "Show error". */
  error: string
}

type Known = Pick<Blocker, 'point' | 'reason' | 'action'>

function fromCheck(c: UpgradeCheck): Known {
  switch (c.code) {
    case 'docker_engine':
      // The check has no kind that tells the two failures apart.
      return {
        point: 'restart',
        reason: c.message.includes('known-bad') ? 'dockerVersion' : 'docker',
        action: 'fix',
      }
    case 'running_work':
      return { point: 'restart', reason: 'work', action: 'work' }
    case 'disk_space':
      return { point: 'backup', reason: 'disk', action: 'disk' }
    case 'control_plane_backup':
      return { point: 'backup', reason: 'backup', action: 'backup' }
    case 'schema_compat':
      return { point: 'safe', reason: 'schema', action: 'recheck' }
    case 'release_signature':
    case 'release_verifier':
      return {
        point: 'safe',
        reason: c.status === 'pending' ? 'publishing' : 'signature',
        action: 'recheck',
      }
    default:
      return { point: 'safe', reason: 'other', action: 'recheck' }
  }
}

/** readableError decodes URL-encoded parts, such as a socket path, and leaves the rest alone. */
export function readableError(message: string): string {
  return message.replace(/(?:%[0-9a-f]{2})+/gi, (part) => {
    try {
      return decodeURIComponent(part)
    } catch {
      return part
    }
  })
}

/** upgradeBlockers lists what stops an update, the one to solve first at the top. */
export function upgradeBlockers({
  preflight,
  plan,
  install,
}: {
  preflight: UpdatePreflight | undefined
  plan: SelfUpgradePlan | undefined
  install: SelfUpgradeInstall | undefined
}): Blocker[] {
  const out: Blocker[] = []
  if (install?.blocker || plan?.can_apply === false) {
    out.push({
      id: 'self',
      reason: 'self',
      action: 'host',
      error: readableError(install?.reason || plan?.cannot_apply_reason || ''),
    })
  }
  for (const c of preflight?.checks ?? []) {
    if (c.status !== 'fail' && c.status !== 'pending') continue
    out.push({
      ...fromCheck(c),
      id: c.code,
      name: c.name,
      hint: c.hint,
      error: readableError(c.message),
    })
  }
  const block = plan?.can_apply ? upgradeBlockReason(plan) : null
  if (block?.kind === 'disk' && !out.some((b) => b.reason === 'disk')) {
    out.push({
      id: 'plan_disk',
      point: 'backup',
      reason: 'disk',
      action: 'disk',
      error: '',
    })
  }
  if (block?.kind === 'notes') {
    out.push({
      id: 'plan_notes',
      point: 'safe',
      reason: 'notes',
      action: 'recheck',
      error: '',
    })
  }
  return out
}

// ref: 6d8b2a240ee5
