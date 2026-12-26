import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import {
  ArchiveRestoreGlassIcon,
  RefreshCwGlassIcon,
  ShieldCheckGlassIcon,
} from '@thesvg/ui-react'
import { cn } from '@/lib/utils'
import type { SelfUpgradePlan } from '@/queries/selfUpgrade'
import type { Blocker, PointKey } from './upgradePoints'
import { RevealText } from './VersionText'

const ICON = {
  safe: ShieldCheckGlassIcon,
  restart: RefreshCwGlassIcon,
  backup: ArchiveRestoreGlassIcon,
}

function Point({
  id,
  title,
  amber,
  children,
}: {
  id: PointKey
  title: string
  amber: boolean
  children: ReactNode
}) {
  const Icon = ICON[id]
  return (
    <li
      data-point={id}
      data-state={amber ? 'warn' : 'ok'}
      className="flex min-w-0 items-start gap-2.5"
    >
      <Icon
        aria-hidden="true"
        className={cn(
          'mt-0.5 size-5 shrink-0',
          amber ? 'text-tone-warning' : 'text-brand',
        )}
      />
      <div className="min-w-0 flex-1">
        <p className="text-sm font-medium">{title}</p>
        <div className="text-xs text-muted-foreground">{children}</div>
      </div>
    </li>
  )
}

function lastFolder(path: string): string {
  const parts = path.split('/').filter(Boolean)
  return parts.length > 1 ? `.../${parts.at(-1)}` : path
}

/** UpdateTiles is the slim three point row: is it safe, what stops, what is kept. */
export function UpdateTiles({
  plan,
  migrations,
  skipBackup,
  blockers,
}: {
  /** Absent when nothing newer is out: the points then say what an update always does. */
  plan?: SelfUpgradePlan
  migrations?: number
  skipBackup: boolean
  /** Only colours a point; what to do about it lives in the fix list. */
  blockers: Blocker[]
}) {
  const { t } = useTranslation(['updates', 'upgradeSafety'])
  const breaking = plan?.breaking ?? []
  const backup = plan?.backup
  const blocked = (point: PointKey) => blockers.some((b) => b.point === point)
  const review = breaking.length > 0 || blocked('safe')
  const facts = [
    typeof migrations !== 'number'
      ? ''
      : migrations > 0
        ? t('upgradeSafety:change.migrations', { count: migrations })
        : t('upgradeSafety:change.noMigrations'),
    breaking.length > 0
      ? t('upgradeSafety:change.breaking', { count: breaking.length })
      : t('upgradeSafety:change.noBreaking'),
  ].filter(Boolean)
  return (
    <ul
      aria-label={t('hero.pointsLabel')}
      className="grid gap-x-6 gap-y-3 border-t border-foreground/8 pt-4 md:grid-cols-3"
    >
      <Point
        id="safe"
        amber={review}
        title={review ? t('points.safe.review') : t('points.safe.title')}
      >
        {plan ? facts.join(' · ') : t('points.safe.idle')}
      </Point>
      <Point
        id="restart"
        amber={blocked('restart')}
        title={t('points.restart.title')}
      >
        {plan?.downtime_seconds
          ? t('points.restart.timed', { seconds: plan.downtime_seconds })
          : t('points.restart.body')}
      </Point>
      <Point
        id="backup"
        amber={skipBackup || backup?.will_take === false || blocked('backup')}
        title={t('points.backup.title')}
      >
        {skipBackup ? (
          t('points.backup.skipped')
        ) : backup?.will_take === false ? (
          t('points.backup.none')
        ) : backup?.dir ? (
          <RevealText
            short={lastFolder(backup.dir)}
            full={backup.dir}
            className="font-mono"
          />
        ) : (
          t('points.backup.body')
        )}
      </Point>
    </ul>
  )
}

// ref: 902c227471b6
