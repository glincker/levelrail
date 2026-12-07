import { createFileRoute } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { SleepPage } from '../../../components/sleep/SleepPage'
import { pickStringSearch } from '../../../lib/urlDialog'
import { useIsStaticSite } from '../../../queries/staticSites'

export const Route = createFileRoute('/apps/$name/sleep')({
  validateSearch: (search: Record<string, unknown>): { panel?: string } =>
    pickStringSearch(search, ['panel']),
  component: SleepSection,
})

function SleepSection() {
  const { name } = Route.useParams()
  const { t } = useTranslation('sleepHistory')
  const isStatic = useIsStaticSite(name)

  if (isStatic) {
    return <p className="text-sm text-muted-foreground">{t('page.static')}</p>
  }
  return <SleepPage key={name} appName={name} />
}

// ref: a9b33776803d
