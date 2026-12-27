import { lazy, Suspense, useState, type ReactNode } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  ArchiveRestoreGlassIcon,
  CalendarClockGlassIcon,
  ClockGlassIcon,
  GitTagGlassIcon,
  HealthCheckGlassIcon,
  MegaphoneGlassIcon,
} from '@thesvg/ui-react'
import {
  ANNOUNCEMENTS_CARD_ID,
  AnnouncementsCard,
} from '@/components/announcements/AnnouncementsCard'
import { AnnouncementsPanel } from '@/components/announcements/AnnouncementsPanel'
import { SettingsSection } from '@/components/settingsKit/SettingsSection'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { ModalShell } from '@/components/ui/modal-shell'
import { Skeleton } from '@/components/ui/skeleton'
import {
  ATTEMPTS_SECTION_ID,
  AUTO_UPDATES_ID,
  ROLLBACK_SECTION_ID,
  SAFETY_CHECKS_ID,
  SKIPPED_RELEASES_ID,
} from '@/lib/updatesAnchors'
import {
  selfUpgradePlanQueryOptions,
  type SelfUpgradeSkipped,
} from '@/queries/selfUpgrade'
import type { UpdateStatus } from '@/queries/updates'
import { RestorePoints } from '../RestorePoints'
import { ZoneSuggestion } from '../ZoneSuggestion'
import { AutoUpdatesCard } from './AutoUpdatesCard'
import { HistoryPanel } from './HistoryPanel'
import { SafetyPanel } from './SafetyPanel'

const SafetyDetails = lazy(() =>
  import('./SafetyDetails').then((m) => ({ default: m.SafetyDetails })),
)
const HistoryBody = lazy(() =>
  import('./UpdatesSectionBodies').then((m) => ({ default: m.HistoryBody })),
)
const RestoreBody = lazy(() =>
  import('./UpdatesSectionBodies').then((m) => ({ default: m.RestoreBody })),
)
const SkippedBody = lazy(() =>
  import('./UpdatesSectionBodies').then((m) => ({ default: m.SkippedBody })),
)

const LATEST_POINTS = 3
const LATEST_RELEASES = 4

type Detail = 'checks' | 'history' | 'restore' | 'skipped' | 'announcements'

function Pad({ children }: { children: ReactNode }) {
  return <div className="px-4 py-3">{children}</div>
}

function OpenButton({
  label,
  panel,
  onClick,
}: {
  label: string
  panel: string
  onClick: () => void
}) {
  return (
    <Button
      type="button"
      size="xs"
      variant="ghost"
      aria-haspopup="dialog"
      aria-label={`${label}: ${panel}`}
      onClick={onClick}
    >
      {label}
    </Button>
  )
}

function SkippedList({ releases }: { releases: SelfUpgradeSkipped[] }) {
  const { t } = useTranslation(['updates', 'upgradeSafety'])
  return (
    <ul className="space-y-2">
      {releases.slice(0, LATEST_RELEASES).map((r) => (
        <li key={r.version} className="flex flex-wrap items-center gap-2">
          <span className="text-sm font-medium">{r.version}</span>
          {r.breaking.length > 0 ? (
            <Badge variant="warning">
              {t('upgradeSafety:change.breaking', { count: r.breaking.length })}
            </Badge>
          ) : null}
        </li>
      ))}
    </ul>
  )
}

/** PanelGrid is everything under the updates hero: one panel per topic, with the long version in a modal. */
export function PanelGrid({ status }: { status: UpdateStatus }) {
  const { t } = useTranslation(['updates', 'announcements', 'common'])
  const [detail, setDetail] = useState<Detail>('checks')
  // Apart from the choice, so the modal keeps its content while it closes.
  const [open, setOpen] = useState(false)
  const show = (next: Detail) => {
    setDetail(next)
    setOpen(true)
  }
  const plan = useQuery({
    ...selfUpgradePlanQueryOptions(''),
    enabled: status.update_available,
  })
  // The hero already covers a single release.
  const skipped = status.update_available ? (plan.data?.skipped ?? []) : []
  const showSkipped = skipped.length > 1
  const more = t('foundation.banner.details', { ns: 'common' })

  const titles: Record<Detail, string> = {
    checks: t('quick.more.checks'),
    history: t('quick.more.history'),
    restore: t('history.title'),
    skipped: t('skipped.title'),
    announcements: t('card.title', { ns: 'announcements' }),
  }
  const bodies: Record<Detail, ReactNode> = {
    checks: <SafetyDetails onOpenRollback={() => show('restore')} />,
    history: <HistoryBody currentVersion={status.current_version} />,
    restore: <RestoreBody />,
    skipped: <SkippedBody />,
    announcements: <AnnouncementsCard />,
  }

  return (
    <div className="@container">
      {/* Old links to this section still land here when it has nothing to list. */}
      {showSkipped ? null : (
        <span id={SKIPPED_RELEASES_ID} className="block scroll-mt-28" />
      )}
      <div className="grid grid-cols-1 gap-3 @2xl:grid-cols-2">
        <SettingsSection
          id={AUTO_UPDATES_ID}
          icon={<CalendarClockGlassIcon className="size-4" />}
          title={t('quick.title')}
        >
          <ZoneSuggestion />
          <AutoUpdatesCard />
        </SettingsSection>
        <SettingsSection
          id={SAFETY_CHECKS_ID}
          icon={<HealthCheckGlassIcon className="size-4" />}
          title={titles.checks}
          actions={
            <OpenButton
              label={more}
              panel={titles.checks}
              onClick={() => show('checks')}
            />
          }
        >
          <Pad>
            <SafetyPanel />
          </Pad>
        </SettingsSection>
        <SettingsSection
          id={ATTEMPTS_SECTION_ID}
          icon={<ClockGlassIcon className="size-4" />}
          title={titles.history}
          actions={
            <OpenButton
              label={more}
              panel={titles.history}
              onClick={() => show('history')}
            />
          }
        >
          <Pad>
            <HistoryPanel />
          </Pad>
        </SettingsSection>
        <SettingsSection
          id={ROLLBACK_SECTION_ID}
          icon={<ArchiveRestoreGlassIcon className="size-4" />}
          title={t('quick.more.restore')}
          info={t('restorePoints.description')}
          actions={
            <OpenButton
              label={more}
              panel={titles.restore}
              onClick={() => show('restore')}
            />
          }
        >
          <Pad>
            <RestorePoints limit={LATEST_POINTS} />
          </Pad>
        </SettingsSection>
        {showSkipped ? (
          <SettingsSection
            id={SKIPPED_RELEASES_ID}
            icon={<GitTagGlassIcon className="size-4" />}
            title={titles.skipped}
            actions={
              <OpenButton
                label={more}
                panel={titles.skipped}
                onClick={() => show('skipped')}
              />
            }
          >
            <Pad>
              <SkippedList releases={skipped} />
            </Pad>
          </SettingsSection>
        ) : null}
        <SettingsSection
          id={ANNOUNCEMENTS_CARD_ID}
          className={showSkipped ? undefined : '@2xl:col-span-2'}
          icon={<MegaphoneGlassIcon className="size-4" />}
          title={titles.announcements}
          actions={
            <OpenButton
              label={t('page.settings', { ns: 'announcements' })}
              panel={titles.announcements}
              onClick={() => show('announcements')}
            />
          }
        >
          <Pad>
            <AnnouncementsPanel />
          </Pad>
        </SettingsSection>
      </div>
      <ModalShell
        open={open}
        onOpenChange={setOpen}
        size="lg"
        title={titles[detail]}
      >
        <div className="space-y-4">
          <Suspense fallback={<Skeleton className="h-40 w-full" />}>
            {bodies[detail]}
          </Suspense>
        </div>
      </ModalShell>
    </div>
  )
}

// ref: 80d21dc81012
