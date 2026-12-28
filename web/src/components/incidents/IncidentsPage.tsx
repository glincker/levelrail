import { useTranslation } from 'react-i18next'
import { InboxGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { EmptyState } from '@/components/ui/empty-state'
import { Input } from '@/components/ui/input'
import { NativeSelect } from '@/components/ui/native-select'
import { downloadCsv } from '@/lib/csvExport'
import { useIncidents } from '../../queries/incidents'
import { IncidentDetail } from './IncidentDetail'
import { ProviderOutageBanner } from '../ProviderOutageBanner'
import {
  filterIncidents,
  INCIDENT_SOURCES,
  INCIDENT_STATES,
  parseIncidentSearch,
  type IncidentSearch,
} from './incidentSearch'
import { IncidentsList } from './IncidentsSection'

export function IncidentsPage({
  search,
  onSearch,
}: {
  search: IncidentSearch
  onSearch: (next: IncidentSearch) => void
}) {
  const { t } = useTranslation('monitors')
  const { t: ts } = useTranslation('statusPage')
  const { t: ta } = useTranslation('incidentActions')
  const query = useIncidents()
  const open = query.data?.find((i) => i.id === search.id)
  const set = (patch: Record<string, string>) => {
    onSearch(parseIncidentSearch({ ...search, ...patch }))
  }

  if (search.id) {
    return (
      <div className="space-y-3">
        <ProviderOutageBanner />
        <Button
          type="button"
          size="sm"
          variant="ghost"
          onClick={() => {
            onSearch({ ...search, id: undefined })
          }}
        >
          {t('incidents.page.back')}
        </Button>
        <h1 className="text-lg font-semibold break-words">
          {open?.title ?? t('incidents.title')}
        </h1>
        <IncidentDetail key={search.id} id={search.id} />
      </div>
    )
  }

  const shown = filterIncidents(query.data ?? [], search)
  const exportCsv = () => {
    downloadCsv('incidents.csv', [
      [
        ts('export.title'),
        ts('export.state'),
        ts('export.source'),
        ts('export.started'),
        ts('export.acknowledged'),
        ts('export.acknowledgedBy'),
        ts('export.resolved'),
      ],
      ...shown.map((i) => [
        i.title,
        i.internal_state,
        i.source,
        i.starts_at,
        i.acknowledged_at ?? '',
        i.acknowledged_by ?? '',
        i.internal_resolved_at ?? '',
      ]),
    ])
  }

  return (
    <div className="space-y-3">
      <h1 className="text-lg font-semibold">{t('incidents.title')}</h1>
      <ProviderOutageBanner />
      <div className="flex flex-wrap gap-2">
        <NativeSelect
          aria-label={t('incidents.page.stateFilter')}
          value={search.state ?? ''}
          onChange={(e) => {
            set({ state: e.target.value })
          }}
        >
          <option value="">{t('incidents.page.allStates')}</option>
          {INCIDENT_STATES.map((s) => (
            <option key={s} value={s}>
              {t(`incidents.state.${s}`)}
            </option>
          ))}
        </NativeSelect>
        <NativeSelect
          aria-label={t('incidents.page.sourceFilter')}
          value={search.source ?? ''}
          onChange={(e) => {
            set({ source: e.target.value })
          }}
        >
          <option value="">{t('incidents.page.allSources')}</option>
          {INCIDENT_SOURCES.map((s) => (
            <option key={s} value={s}>
              {t(`incidents.page.source.${s}`)}
            </option>
          ))}
        </NativeSelect>
        <Input
          type="search"
          className="w-56"
          aria-label={t('incidents.page.search')}
          placeholder={t('incidents.page.search')}
          value={search.q ?? ''}
          onChange={(e) => {
            set({ q: e.target.value })
          }}
        />
        <Button
          type="button"
          variant="outline"
          disabled={shown.length === 0}
          onClick={exportCsv}
        >
          {ts('export.action')}
        </Button>
      </div>
      {query.isError ? (
        <p role="alert" className="text-sm text-destructive">
          {t('incidents.loadError', { message: query.error.message })}
        </p>
      ) : query.data === null ? (
        <p className="text-sm text-muted-foreground">
          {t('incidents.page.unavailable')}
        </p>
      ) : query.data && query.data.length > 0 && shown.length === 0 ? (
        <EmptyState
          kind="no-results"
          icon={<InboxGlassIcon className="size-5" aria-hidden="true" />}
          title={ta('noMatch')}
          action={
            <Button
              type="button"
              size="sm"
              variant="outline"
              onClick={() => {
                onSearch({})
              }}
            >
              {ta('clearFilters')}
            </Button>
          }
        />
      ) : query.data ? (
        <IncidentsList
          incidents={shown}
          monitorName={() => undefined}
          onOpen={(id) => {
            onSearch({ ...search, id })
          }}
        />
      ) : null}
    </div>
  )
}

// ref: f58aa19b9b3d
