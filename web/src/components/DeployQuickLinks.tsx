import { useTranslation } from 'react-i18next'
import { Link } from '@tanstack/react-router'
import {
  ActivityGlassIcon,
  BellGlassIcon,
  RestoreGlassIcon,
  ScrollGlassIcon,
  type UiIcon,
} from '@thesvg/ui-react'
import { Card } from '@/components/ui/card'
import { GoLiveCta } from './golive/GoLiveCta'

// Links into this app's own already-existing sections (same routes and
// icons as AppScopedSidebar.tsx's Observe/Deploy groups), not a parallel
// set of destinations invented for this page.
export function DeployQuickLinks({ appName }: { appName: string }) {
  const { t } = useTranslation('deploys')
  return (
    <div className="space-y-3">
      <GoLiveCta app={appName} />
      <div className="grid grid-cols-2 gap-3 sm:grid-cols-4">
        <Link
          to="/apps/$name/logs"
          params={{ name: appName }}
          className="block"
        >
          <QuickLinkCard
            icon={ScrollGlassIcon}
            label={t('quickLinks.logs')}
            description={t('quickLinks.logsDesc')}
          />
        </Link>
        <Link
          to="/apps/$name/metrics"
          params={{ name: appName }}
          className="block"
        >
          <QuickLinkCard
            icon={ActivityGlassIcon}
            label={t('quickLinks.metrics')}
            description={t('quickLinks.metricsDesc')}
          />
        </Link>
        <Link
          to="/apps/$name/alerts"
          params={{ name: appName }}
          className="block"
        >
          <QuickLinkCard
            icon={BellGlassIcon}
            label={t('quickLinks.alerts')}
            description={t('quickLinks.alertsDesc')}
          />
        </Link>
        <Link
          to="/apps/$name/deploys"
          params={{ name: appName }}
          className="block"
        >
          <QuickLinkCard
            icon={RestoreGlassIcon}
            label={t('quickLinks.history')}
            description={t('quickLinks.historyDesc')}
          />
        </Link>
      </div>
    </div>
  )
}

function QuickLinkCard({
  icon: LinkIcon,
  label,
  description,
}: {
  icon: UiIcon
  label: string
  description: string
}) {
  return (
    <Card
      size="sm"
      className="h-full gap-1 p-3 transition-colors hover:bg-muted/50"
    >
      <LinkIcon className="size-5 text-muted-foreground" aria-hidden="true" />
      <p className="text-sm font-medium text-foreground">{label}</p>
      <p className="text-xs text-muted-foreground">{description}</p>
    </Card>
  )
}
