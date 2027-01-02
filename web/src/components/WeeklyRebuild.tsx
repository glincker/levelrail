import { formatDateTime } from '@/lib/formatDate'
import { LoadError } from '@/components/LoadError'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { ApiErrorAlert } from '@/components/ApiErrorAlert'
import { Switch } from '@/components/ui/switch'
import { apiRequest } from '../lib/apiRequest'
import { useApiMutation } from '../queries/useApiMutation'

const WEEKLY = '0 4 * * 0'

interface RebuildSchedule {
  enabled: boolean
  next_fire_at?: string
  last_result?: string
}

export function WeeklyRebuild({ appName }: { appName: string }) {
  const { t } = useTranslation('rebuildSchedule')
  const url = `/api/v1/apps/${encodeURIComponent(appName)}/rebuild-schedule`
  const key = ['rebuild-schedule', appName] as const
  const options = { fallbackMessage: t('label') }
  const schedule = useQuery({
    queryKey: key,
    queryFn: () => apiRequest<RebuildSchedule>(url, options),
    retry: false,
  })
  const set = useApiMutation({
    fn: (on: boolean) =>
      apiRequest(
        url,
        on
          ? {
              ...options,
              method: 'PUT',
              body: {
                cron: WEEKLY,
                timezone: Intl.DateTimeFormat().resolvedOptions().timeZone,
              },
            }
          : { ...options, method: 'DELETE' },
      ),
    invalidate: [key],
  })
  const data = schedule.data
  if (schedule.isError && !schedule.data) {
    return (
      <LoadError
        title={t('label')}
        error={schedule.error}
        onRetry={() => void schedule.refetch()}
      />
    )
  }
  if (!data) return null
  return (
    <div className="space-y-1 text-sm">
      <label className="flex items-center justify-between gap-2">
        <span>{t('label')}</span>
        <Switch
          checked={data.enabled}
          disabled={set.isPending}
          onCheckedChange={(on: boolean) => {
            set.mutate(on)
          }}
        />
      </label>
      {data.enabled && data.next_fire_at ? (
        <p className="text-muted-foreground">
          {t('next', {
            when: formatDateTime(data.next_fire_at),
          })}
        </p>
      ) : null}
      {data.last_result ? (
        <p className="text-muted-foreground">{data.last_result}</p>
      ) : null}
      {set.error ? <ApiErrorAlert error={set.error} /> : null}
    </div>
  )
}

// ref: c7cbde4119fd
