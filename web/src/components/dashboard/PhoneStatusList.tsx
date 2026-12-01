import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { sortApps } from '../../lib/dashboardApps'
import { appPanelQueryOptions } from '../../queries/appPages'
import { PhoneAppCard } from './PhoneAppCard'

// Stays under the api gate's sample limit so the list paints first.
const PHONE_SHOWN = 20

/** Phone-only home: replaces the apps panel below the md breakpoint. */
export function PhoneStatusList() {
  const { t } = useTranslation('dashboard')
  const { data } = useQuery(appPanelQueryOptions(PHONE_SHOWN))
  const apps = data?.items ?? []
  if (apps.length === 0) return null
  return (
    <div className="flex flex-col gap-2 md:hidden">
      <ul aria-label={t('phoneHome.list')} className="flex flex-col gap-2">
        {sortApps(apps).map((app) => (
          <PhoneAppCard key={app.name} app={app} />
        ))}
      </ul>
      {data && data.total > apps.length ? (
        <Link
          to="/apps"
          className="text-xs text-muted-foreground hover:text-foreground"
        >
          {t('apps.viewAll', { count: data.total })}
        </Link>
      ) : null}
    </div>
  )
}
