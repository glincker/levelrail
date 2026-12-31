import { LoadError } from '@/components/LoadError'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { ApiErrorAlert } from '@/components/ApiErrorAlert'
import { apiRequest } from '../lib/apiRequest'
import { useApiMutation } from '../queries/useApiMutation'

interface Setting {
  enabled: boolean
}

/** CommitterNotifyToggle mails the pusher when their deploy fails. */
export function CommitterNotifyToggle({ appName }: { appName: string }) {
  const { t } = useTranslation('committerNotify')
  const url = `/api/v1/apps/${encodeURIComponent(appName)}/committer-notify`
  const key = ['committer-notify', appName] as const
  const query = useQuery({
    queryKey: key,
    queryFn: () => apiRequest<Setting>(url, { fallbackMessage: t('failed') }),
    retry: false,
  })
  const save = useApiMutation({
    fn: (enabled: boolean) =>
      apiRequest<Setting>(url, {
        method: 'PUT',
        body: { enabled },
        fallbackMessage: t('failed'),
      }),
    invalidate: [key],
  })
  if (query.isError && !query.data) {
    return (
      <LoadError
        title={t('failed')}
        error={query.error}
        onRetry={() => void query.refetch()}
      />
    )
  }
  if (!query.data) return null
  return (
    <div className="space-y-1 text-sm">
      <label className="flex items-center gap-2 font-medium">
        <input
          type="checkbox"
          checked={query.data.enabled}
          disabled={save.isPending}
          onChange={(e) => {
            save.mutate(e.target.checked)
          }}
        />
        {t('label')}
      </label>
      <p className="text-muted-foreground">{t('hint')}</p>
      {save.error ? <ApiErrorAlert error={save.error} /> : null}
    </div>
  )
}

// ref: df14cb7fa584
