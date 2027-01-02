export const BACKUP_TABS = [
  'today',
  'destinations',
  'history',
  'settings',
] as const
export type BackupTab = (typeof BACKUP_TABS)[number]

export function parseBackupTab(v: unknown): BackupTab | undefined {
  return BACKUP_TABS.find((x) => x === v)
}

/** Anchors other pages link to; both live on the Today tab. */
export const TODAY_ANCHORS = ['readiness-title', 'coverage-list'] as const

// ref: a082dc2b7d92
