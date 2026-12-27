import { useState } from 'react'
import { Link, useRouterState } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { ShellNotice } from '@/components/shell/banners/ShellNotice'
import { buttonVariants } from '@/components/ui/button'
import { useIsRoot } from '../../hooks/useIsRoot'
import { isNudgeSnoozed, snoozeNudge } from '../../lib/accountRecoveryConfig'
import {
  needsAttention,
  useRecoveryStatus,
} from '../../queries/accountRecovery'

// Roots only, home and settings only, and quiet for a week after a dismissal.
export function AccountRecoveryBanner() {
  const isRoot = useIsRoot()
  const { data } = useRecoveryStatus()
  const { t } = useTranslation('accountRecovery', { useSuspense: false })
  const [snoozed, setSnoozed] = useState(() => isNudgeSnoozed())
  const onPage = useRouterState({
    select: (s) =>
      s.location.pathname === '/' ||
      s.location.pathname.startsWith('/settings'),
  })
  if (!isRoot || !onPage || snoozed) return null
  if (!data || !data.nudge || !needsAttention(data.level)) return null
  return (
    <ShellNotice
      kind="accountRecovery"
      tone={data.level === 'exposed' ? 'danger' : 'warning'}
      icon={<TriangleAlertGlassIcon />}
      text={t(`banner.${data.level}`)}
      action={
        <Link
          to="/settings/security"
          hash="account-recovery"
          className={buttonVariants({ variant: 'outline', size: 'sm' })}
        >
          {t('banner.fix')}
        </Link>
      }
      onDismiss={() => {
        snoozeNudge()
        setSnoozed(true)
      }}
    />
  )
}

// ref: 1f7de34b9415
