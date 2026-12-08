import { createFileRoute } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { RadioTowerGlassIcon } from '@thesvg/ui-react'
import { StatusSettingsHub } from '../../components/statusSettings/StatusSettingsHub'
import { PageHeader } from '@/components/shell/PageHeader'
import { pickStringSearch } from '../../lib/urlDialog'

// Opt-in public status page. Each row opens its settings in a sheet (?panel=).
export const Route = createFileRoute('/settings/status-page')({
  validateSearch: (search: Record<string, unknown>): { panel?: string } =>
    pickStringSearch(search, ['panel']),
  component: StatusPageSettingsRoute,
})

function StatusPageSettingsRoute() {
  const { t } = useTranslation('statusPage')
  return (
    <div className="space-y-4">
      <div className="flex items-start gap-3">
        <div className="mt-0.5 flex size-8 shrink-0 items-center justify-center rounded-lg bg-muted text-muted-foreground">
          <RadioTowerGlassIcon className="size-5" aria-hidden="true" />
        </div>
        <PageHeader
          title={t('page.title')}
          description={t('page.description')}
        />
      </div>
      <StatusSettingsHub />
    </div>
  )
}
