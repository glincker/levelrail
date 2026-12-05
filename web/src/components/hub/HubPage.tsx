import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'
import { SegmentedControl } from '@/components/ui/segmented-control'
import { PageTemplate } from '../shell/PageTemplate'
import { DeploymentsSectionTabs } from '../shell/SectionTabGroups'
import { useAppListOptional } from '../../queries/apps'
import { HUB_VIEWS, parseHubSearch, type HubSearch } from '../../lib/hubSearch'
import { HubQueueView } from './HubQueueView'
import { HubRecentView } from './HubRecentView'
import { HubRunnersView } from './HubRunnersView'

export function HubPage({
  search,
  onSearchChange,
}: Readonly<{
  search: HubSearch
  onSearchChange: (next: HubSearch) => void
}>) {
  const { t } = useTranslation('hub')
  const apps = useAppListOptional().data
  const view = search.view ?? 'queue'
  const appNames = useMemo(() => {
    const names = new Set((apps ?? []).map((a) => a.name))
    if (search.app) names.add(search.app)
    return [...names].sort()
  }, [apps, search.app])
  const change = (next: HubSearch) => {
    onSearchChange(parseHubSearch(next))
  }

  let body
  if (view === 'recent') {
    body = (
      <HubRecentView search={search} apps={appNames} onSearchChange={change} />
    )
  } else if (view === 'runners') {
    body = <HubRunnersView />
  } else {
    body = (
      <HubQueueView search={search} apps={appNames} onSearchChange={change} />
    )
  }

  return (
    <PageTemplate
      title={t('title')}
      description={t('description')}
      width="wide"
    >
      <DeploymentsSectionTabs />
      <div className="flex flex-col gap-4">
        <SegmentedControl
          aria-label={t('views.label')}
          className="self-start"
          value={view}
          onValueChange={(next) => {
            change({ view: next, app: search.app })
          }}
          options={HUB_VIEWS.map((v) => ({
            value: v,
            label: t(`views.${v}`),
          }))}
        />
        {body}
      </div>
    </PageTemplate>
  )
}
