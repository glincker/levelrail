import type { RepairSession, RepairStatus } from '../types/repair'

// The session whose chain of deploys includes deployId, newest first.
export function findRepairFor(
  sessions: RepairSession[],
  deployId: string,
): RepairSession | undefined {
  return sessions.find(
    (s) =>
      s.failed_deploy_id === deployId ||
      s.current_deploy_id === deployId ||
      s.attempts.some((a) => a.deploy_id === deployId),
  )
}

export function isRepairPending(status: RepairStatus): boolean {
  return (
    status === 'applying' ||
    status === 'verifying' ||
    status === 'awaiting_approval'
  )
}

// ref: b9182bde915a
