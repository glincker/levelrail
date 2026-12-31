import { Link } from '@tanstack/react-router'
import { ArrowLeftGlassIcon } from '@thesvg/ui-react'
import { NAV_ROW_CLASS } from './CollapsibleSection'
import { SidebarMenuButton, useSidebar } from '@/components/ui/sidebar'
import { Sparkline, StatusPill } from '@/components/kit'
import { useQuery } from '@tanstack/react-query'
import { ApiError } from '../../lib/apiError'
import { appDetailQueryOptions } from '../../queries/apps'
import { useIsStaticSite } from '../../queries/staticSites'
import { useRequestRateSpark } from './useRequestRateSpark'
import { useTranslation } from 'react-i18next'
import { useHealthVerdict } from '../health/useHealthVerdict'
import { VERDICT_TONE } from '../health/verdictStyle'
import { TruncatedText } from '@/components/ui/TruncatedText'

export function AppNavHeader({ name }: { name: string }) {
  const { t: tp } = useTranslation('panelCopy')
  // A missing app is the route's own errorComponent to show; any other error still throws.
  const { data: app, error } = useQuery(appDetailQueryOptions(name))
  if (error && !(error instanceof ApiError && error.status === 404)) throw error
  const { t } = useTranslation('settingsKit')
  const { state } = useSidebar()
  const { verdict } = useHealthVerdict(name, !useIsStaticSite(name))
  const spark = useRequestRateSpark(name)
  const rail = state === 'collapsed'
  // Conditions lag a Stop by a reconcile pass; the desired state does not.
  const health = app?.suspended
    ? ({ state: 'stopped', label: 'stopped' } as const)
    : verdict

  return (
    <div className="flex flex-col gap-1 px-2 pt-1">
      <SidebarMenuButton
        render={<Link to="/apps" activeOptions={{ exact: true }} />}
        tooltip="Back to Apps"
        className={NAV_ROW_CLASS}
      >
        <ArrowLeftGlassIcon size="1.4em" />
        <span>{tp('more.allApps')}</span>
      </SidebarMenuButton>
      {rail ? null : (
        <div className="flex flex-col gap-1.5 rounded-xl border border-sidebar-border bg-sidebar-raised px-3 py-2">
          <div className="flex items-center justify-between gap-2">
            <TruncatedText
              as="span"
              text={app?.name ?? name}
              className="truncate text-sm font-semibold text-sidebar-foreground"
            />
            <StatusPill
              tone={VERDICT_TONE[health.state]}
              label={t(`healthPage.state.${health.label}`)}
              live={health.label === 'reconciling'}
              size="sm"
            />
          </div>
          {spark.length > 1 ? (
            <Sparkline
              values={spark}
              width="fill"
              height={20}
              ariaLabel={tp('more.requestRate')}
            />
          ) : null}
        </div>
      )}
    </div>
  )
}
