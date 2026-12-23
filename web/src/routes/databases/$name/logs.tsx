import { createFileRoute } from '@tanstack/react-router'
import { MonitoringTabs } from '../../../components/databases/home/MonitoringTabs'
import { SearchGlassIcon, TerminalGlassIcon } from '@thesvg/ui-react'
import { useTranslation } from 'react-i18next'
import { parseDatabaseLogsSearch } from '../../../lib/observabilitySearch'
import type { DatabaseLogsSearch } from '../../../lib/observabilitySearch'
import { useDatabaseStatus } from '../../../queries/databases'
import { DatabaseLogSearchPanel } from '../../../components/DatabaseLogSearchPanel'
import { LiveDatabaseLogViewer } from '../../../components/LiveDatabaseLogViewer'
import { Tabs, TabsList, TabsTrigger, TabsContent } from '@/components/ui/tabs'

// Live tail plus stored search for one database's container. Tab, query and
// range live in the URL so a search can be linked.
export const Route = createFileRoute('/databases/$name/logs')({
  validateSearch: parseDatabaseLogsSearch,
  component: LogsSection,
})

function LogsSection() {
  const { name } = Route.useParams()
  // Same cache key the parent layout route's loader already primed
  // (routes/databases/$name.tsx), so this is free: needed here so an
  // empty live tail can explain *why* (this database's own current
  // reconcile condition) instead of leaving a blank terminal with no
  // way to tell "still starting" from "broken".
  const { data: conditions } = useDatabaseStatus(name)
  const { t } = useTranslation('observability')
  const search = Route.useSearch()
  const navigate = Route.useNavigate()
  const update = (patch: DatabaseLogsSearch) => {
    void navigate({
      search: (prev) => ({ ...prev, ...patch }),
      replace: true,
    })
  }

  return (
    <>
      <MonitoringTabs name={name} />
      <Tabs
        value={search.tab ?? 'live'}
        onValueChange={(tab) => {
          update({ tab: tab === 'search' ? 'search' : undefined })
        }}
        className="flex h-full flex-col gap-3"
      >
        <TabsList className="w-fit">
          <TabsTrigger value="live" className="gap-1.5">
            <TerminalGlassIcon className="size-5" aria-hidden="true" />
            {t('databaseLogs.liveTab')}
          </TabsTrigger>
          <TabsTrigger value="search" className="gap-1.5">
            <SearchGlassIcon className="size-5" aria-hidden="true" />
            {t('databaseLogs.searchTab')}
          </TabsTrigger>
        </TabsList>

        <TabsContent value="live" className="flex-1">
          <LiveDatabaseLogViewer databaseName={name} conditions={conditions} />
        </TabsContent>
        <TabsContent value="search" className="flex-1">
          <DatabaseLogSearchPanel
            databaseName={name}
            search={search}
            onSearchChange={update}
          />
        </TabsContent>
      </Tabs>
    </>
  )
}
