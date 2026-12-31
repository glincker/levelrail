import { useTranslation } from 'react-i18next'
import { useQuery } from '@tanstack/react-query'
import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { appListQueryOptions } from '../queries/apps'
import type {
  PipelineOverviewFilters as Filters,
  PipelineOverviewStatusFilter,
} from '../types/pipelineOverview'
import type { PipelineTrigger } from '../types/pipelines'

const ALL = 'all'

const STATUS_OPTIONS: PipelineOverviewStatusFilter[] = [
  'running',
  'failed',
  'succeeded',
  'cancelled',
  'waiting_approval',
  'held',
]

const TRIGGER_OPTIONS: PipelineTrigger[] = [
  'push',
  'pull_request',
  'tag',
  'manual',
  'schedule',
  'api',
  'pipeline',
  'alert',
  'cert_renewed',
]

export function PipelineOverviewFilters({
  filters,
  onChange,
}: {
  filters: Filters
  onChange: (next: Filters) => void
}) {
  const { t } = useTranslation('pipelines')
  const { data: apps } = useQuery(appListQueryOptions())
  return (
    <div className="flex flex-wrap items-center gap-2">
      <Select
        value={filters.status ?? ALL}
        onValueChange={(v) =>
          onChange({
            ...filters,
            status:
              v && v !== ALL ? (v as PipelineOverviewStatusFilter) : undefined,
          })
        }
      >
        <SelectTrigger
          className="w-40"
          aria-label={t('overviewFilters.status')}
        >
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          <SelectItem value={ALL}>
            {t('overviewFilters.allStatuses')}
          </SelectItem>
          {STATUS_OPTIONS.map((o) => (
            <SelectItem key={o} value={o}>
              {' '}
              {t(`overviewFilters.${o}`)}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
      <Select
        value={filters.app ?? ALL}
        onValueChange={(v) =>
          onChange({ ...filters, app: v && v !== ALL ? v : undefined })
        }
      >
        <SelectTrigger className="w-40" aria-label={t('overviewFilters.app')}>
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          <SelectItem value={ALL}>{t('overviewFilters.allApps')}</SelectItem>
          {(apps ?? []).map((a) => (
            <SelectItem key={a.name} value={a.name}>
              {a.name}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
      <Select
        value={filters.trigger ?? ALL}
        onValueChange={(v) =>
          onChange({
            ...filters,
            trigger: v && v !== ALL ? (v as PipelineTrigger) : undefined,
          })
        }
      >
        <SelectTrigger
          className="w-40"
          aria-label={t('overviewFilters.trigger')}
        >
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          <SelectItem value={ALL}>
            {t('overviewFilters.allTriggers')}
          </SelectItem>
          {TRIGGER_OPTIONS.map((trigger) => (
            <SelectItem key={trigger} value={trigger}>
              {' '}
              {trigger}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
      <Input
        className="w-44"
        aria-label={t('overviewFilters.name')}
        placeholder={t('overviewFilters.name')}
        value={filters.pipeline ?? ''}
        onChange={(e) =>
          onChange({ ...filters, pipeline: e.target.value || undefined })
        }
      />
    </div>
  )
}
