import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { InfoGlassIcon, WrenchGlassIcon } from '@thesvg/ui-react'
import { ShellNotice } from '@/components/shell/banners/ShellNotice'
import { dismissBanner, isBannerDismissed } from '@/lib/bannerDismissal'
import {
  useMaintenanceBanner,
  type ScheduledMaintenance,
} from '../../queries/scheduledMaintenance'
import { WindowActions } from './WindowActions'

// Notices for maintenance that is running or about to start. An upcoming
// window can be dismissed; an active one stays until it ends.
export function MaintenanceBanner() {
  const { data } = useMaintenanceBanner()
  return (data ?? []).map((w) => <WindowNotice key={w.id} window={w} />)
}

function WindowNotice({ window: w }: { window: ScheduledMaintenance }) {
  const { t, i18n } = useTranslation('maintenance')
  const dismissId = `maintenance-${w.id}`
  const [hidden, setHidden] = useState(() => isBannerDismissed(dismissId))
  const active = w.state === 'active'
  if (hidden && !active) return null
  const fmt = new Intl.DateTimeFormat(i18n.language, {
    dateStyle: 'medium',
    timeStyle: 'short',
  })
  const scope =
    w.scope === 'all'
      ? t('scope.all')
      : t(`scope.${w.scope}`, { target: w.target ?? '' })
  return (
    <ShellNotice
      kind={active ? 'maintenanceActive' : 'maintenanceUpcoming'}
      instance={w.id}
      tone={active ? 'warning' : 'info'}
      icon={active ? <WrenchGlassIcon /> : <InfoGlassIcon />}
      text={t(active ? 'banner.active' : 'banner.upcoming', {
        title: w.title,
        start: fmt.format(new Date(w.starts_at)),
        end: fmt.format(new Date(w.ends_at)),
      })}
      onDismiss={() => {
        dismissBanner(dismissId)
        setHidden(true)
      }}
      details={
        <>
          <p>{w.message}</p>
          <p>
            {scope}
            {w.freeze ? ` ${t('banner.freeze')}` : ''}
            {active && w.silence_alerts ? ` ${t('banner.quiet')}` : ''}
          </p>
          {active ? (
            <div className="flex flex-wrap gap-2">
              <WindowActions window={w} />
            </div>
          ) : null}
        </>
      }
    />
  )
}
