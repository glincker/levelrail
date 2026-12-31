import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { toast } from '@/components/ui/toast'
import {
  ArchiveRestoreGlassIcon,
  ArrowUpGlassIcon,
  RefreshCwGlassIcon,
  SlidersHorizontalGlassIcon,
} from '@thesvg/ui-react'
import { displayVersion } from '../../lib/updateBehind'
import { dismissUpdate, useUpdateDismissed } from '../../lib/updateDismiss'
import {
  safeReleaseUrl,
  updateTone,
  type UpdateInfo,
} from '../../lib/updateNotice'
import {
  onboardingActive,
  useMeOnboarding,
  useSetOnboarding,
} from '../../queries/meOnboarding'
import { updatesQueryOptions } from '../../queries/updates'
import {
  policyQueryOptions,
  useDismissAutoNotice,
} from '../../queries/upgradeSchedule'
import { useIsRoot } from '../../hooks/useIsRoot'
import {
  INTENT_PATHS,
  MEMBER_STEPS,
  placeOnPath,
  resumeStep,
} from '../onboarding/onboardingSteps'
import { readRun } from '../../lib/onboardingRun'
import { AutoUpdateDetails } from './AutoUpdateDetails'
import { NoticesBubble } from './NoticesBubble'
import { QuietNotices, type QuietNotice } from './QuietNotices'

const RESTORE_KEY = 'dashboard.restoreDue.dismissed.v1'

// No server preference covers this nudge, so it is remembered in this browser.
function useRestoreDismissed(): [boolean, () => void] {
  const [dismissed, setDismissed] = useState(() => {
    try {
      return window.localStorage.getItem(RESTORE_KEY) === '1'
    } catch {
      return false
    }
  })
  return [
    dismissed,
    () => {
      setDismissed(true)
      try {
        window.localStorage.setItem(RESTORE_KEY, '1')
      } catch {
        // Storage can be blocked; the note then only hides for this visit.
      }
    },
  ]
}

function useAutoUpdateNotice(): QuietNotice | null {
  const { t } = useTranslation(['dashboard', 'updates'])
  const policy = useQuery(policyQueryOptions())
  const dismiss = useDismissAutoNotice()
  if (!policy.data?.notice) return null
  return {
    id: 'auto-update',
    icon: <RefreshCwGlassIcon />,
    title: t('quiet.autoUpdate.title'),
    line: t('quiet.autoUpdate.line'),
    action: {
      label: t('updates:autoUpdate.notice.manage'),
      to: '/settings/updates',
    },
    details: <AutoUpdateDetails policy={policy.data} />,
    dismissLabel: t('quiet.autoUpdate.dismiss'),
    dismissPending: dismiss.isPending,
    onDismiss: () => {
      dismiss.mutate(undefined, {
        onError: (err) => {
          toast.add({
            title: t('updates:quick.error', { message: err.message }),
            type: 'error',
          })
        },
      })
    },
  }
}

function useReleaseNotice(): QuietNotice | null {
  const { t } = useTranslation('dashboard')
  const updates = useQuery({
    ...updatesQueryOptions(),
    retry: false,
    staleTime: 60 * 60_000,
  })
  const info: UpdateInfo | undefined = updates.data
  const latest = info?.latest_version ?? ''
  const dismissed = useUpdateDismissed(latest)
  if (!info?.update_available || !latest || dismissed) return null
  if (updateTone(info) !== 'neutral') return null
  const href = safeReleaseUrl(info.release_url)
  return {
    id: 'release',
    icon: <ArrowUpGlassIcon />,
    title: t('updateStrip.label'),
    line: `${displayVersion(info.current_version)} ${t('updateStrip.to')} ${displayVersion(latest)}`,
    action: { label: t('quiet.review'), to: '/settings/updates' },
    details: href ? (
      <a
        href={href}
        target="_blank"
        rel="noreferrer"
        className="text-xs font-medium text-foreground underline underline-offset-4"
      >
        {t('updateStrip.whatsNew')}
      </a>
    ) : undefined,
    dismissLabel: t('updateStrip.dismiss', { version: displayVersion(latest) }),
    onDismiss: () => {
      dismissUpdate(latest)
    },
  }
}

function useRestoreNotice(): QuietNotice | null {
  const { t } = useTranslation('dashboard')
  const { data } = useMeOnboarding()
  const [dismissed, dismiss] = useRestoreDismissed()
  if (!onboardingActive(data) || data.restore_due !== true || dismissed) {
    return null
  }
  return {
    id: 'restore',
    icon: <ArchiveRestoreGlassIcon />,
    title: t('restoreDue.title'),
    line: t('restoreDue.body'),
    action: {
      label: t('restoreDue.action'),
      to: '/settings/control-plane-backup',
    },
    dismissLabel: t('restoreDue.dismiss'),
    onDismiss: dismiss,
  }
}

function useSetupNotice(): QuietNotice | null {
  const { t } = useTranslation(['onboarding', 'dashboard'])
  const { data } = useMeOnboarding()
  const dismiss = useSetOnboarding()
  const root = useIsRoot()
  if (!onboardingActive(data)) return null
  if (data.state === 'completed' || data.state === 'dismissed') return null
  // An older account gets WhatsNewCard once instead, then nothing.
  if (data.card === '' || data.card === 'whats_new') return null
  const resuming = data.state !== 'not_started'
  const steps = root ? INTENT_PATHS[readRun().intent ?? 'code'] : MEMBER_STEPS
  const at = resumeStep(steps, placeOnPath(steps, data.current_step))
  return {
    id: 'setup',
    icon: <SlidersHorizontalGlassIcon />,
    title: resuming ? t('card.resumeTitle') : t('card.title'),
    line: resuming
      ? t('card.resumeBody', {
          current: steps.indexOf(at) + 1,
          total: steps.length,
        })
      : t('card.body'),
    action: {
      label: resuming ? t('card.resume') : t('card.start'),
      to: '/welcome',
    },
    dismissLabel: t('card.dismiss'),
    dismissPending: dismiss.isPending,
    onDismiss: () => {
      dismiss.mutate({ state: 'dismissed' })
    },
  }
}

/** DashboardNotices is the dashboard's one home for informational notes; the dock bubble adds platform warnings. */
export function DashboardNotices({
  bubble = false,
  warningsOnly = false,
}: {
  bubble?: boolean
  /** The page already lists the notes, so the bubble does not repeat them. */
  warningsOnly?: boolean
}) {
  const notices = [
    useSetupNotice(),
    useRestoreNotice(),
    useReleaseNotice(),
    useAutoUpdateNotice(),
  ].filter((n): n is QuietNotice => n !== null)
  return bubble ? (
    <NoticesBubble notices={warningsOnly ? [] : notices} />
  ) : (
    <QuietNotices notices={notices} />
  )
}

// ref: 8da91d333cb9
