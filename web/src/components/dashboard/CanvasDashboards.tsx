import { useTranslation } from 'react-i18next'
import { LayoutDashboardGlassIcon } from '@thesvg/ui-react'
import { PageTemplate } from '@/components/shell/PageTemplate'
import { DashboardViews } from './DashboardViews'

/** Saved and built-in boards inside the Canvas shell, which has no home Dashboard. */
export function CanvasDashboards({ board }: { board?: string }) {
  const { t } = useTranslation('common')
  return (
    <PageTemplate
      title={t('shell.nav.dashboard')}
      icon={<LayoutDashboardGlassIcon size="1.4em" />}
    >
      <DashboardViews start={null} hasApps board={board ?? 'metrics'} />
    </PageTemplate>
  )
}

// ref: 13593d4d54ae
