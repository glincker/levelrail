import { useQuery } from '@tanstack/react-query'
import { Link, useRouterState } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { LockGlassIcon } from '@thesvg/ui-react'
import { ShellNotice } from '@/components/shell/banners/ShellNotice'
import { buttonVariants } from '@/components/ui/button'
import { useIsRoot } from '../../hooks/useIsRoot'
import { formatAbsolute } from '../../lib/dateFormat'
import { lockActorLabel } from '../../lib/emergencyActor'
import { useEmergencyLock } from '../../queries/emergencyLock'
import { userListQueryOptions } from '../../queries/users'

// Roots only: the lock state is a root read. Everyone else meets the 423 on the deploy itself.
export function EmergencyLockBanner() {
  const isRoot = useIsRoot()
  const { data } = useEmergencyLock(isRoot)
  const { data: users } = useQuery({
    ...userListQueryOptions(),
    enabled: isRoot && data?.locked === true,
  })
  const { t } = useTranslation('emergencyLock', { useSuspense: false })
  const onPolicy = useRouterState({
    select: (s) => s.location.pathname === '/security',
  })
  if (!isRoot || data?.locked !== true) return null
  const who = lockActorLabel(data.locked_by, users, t('unknownActor'))
  return (
    <ShellNotice
      kind="emergencyLock"
      tone="warning"
      icon={<LockGlassIcon />}
      text={t('banner.title')}
      action={
        onPolicy ? undefined : (
          <Link
            to="/security"
            search={{ tab: 'policy' }}
            className={buttonVariants({ variant: 'outline', size: 'sm' })}
          >
            {t('banner.action')}
          </Link>
        )
      }
      details={
        data.locked_at || data.reason ? (
          <>
            {data.locked_at ? (
              <p>
                {t('lockedBy', {
                  who,
                  at: formatAbsolute(new Date(data.locked_at)),
                })}
              </p>
            ) : null}
            {data.reason ? <p>{t('reason', { reason: data.reason })}</p> : null}
          </>
        ) : undefined
      }
    />
  )
}
