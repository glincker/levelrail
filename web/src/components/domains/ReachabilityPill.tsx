import type { ReactNode } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { useDoctorReachability } from '../../queries/doctorReachability'

// Compact status for the Domains page: one pill and a link to the full
// checklist. Renders nothing while loading, on error or when forbidden.
export function ReachabilityPill({
  fallback = null,
}: {
  fallback?: ReactNode
}) {
  const { t } = useTranslation('domains')
  const { data } = useDoctorReachability()
  if (!data) return <>{fallback}</>
  const ok = data.status === 'ok'
  return (
    <Link
      to="/settings/system-status"
      aria-label={`${ok ? t('reachability.pillOk') : t('reachability.pillWarn')}. ${t('reachability.openChecklist')}`}
      className="flex items-center gap-1.5 rounded-md text-xs font-medium text-foreground outline-none hover:underline hover:underline-offset-4 focus-visible:ring-2 focus-visible:ring-ring"
    >
      <span
        aria-hidden="true"
        className={
          ok
            ? 'size-2 rounded-full bg-tone-success'
            : 'size-2 rotate-45 rounded-xs bg-tone-warning'
        }
      />
      {ok ? t('reachability.pillOk') : t('reachability.pillWarn')}
    </Link>
  )
}
