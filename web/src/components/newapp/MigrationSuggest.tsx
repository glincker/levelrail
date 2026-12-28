import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { ApiErrorAlert } from '@/components/ApiErrorAlert'
import { Button } from '@/components/ui/button'
import { apiRequest } from '../../lib/apiRequest'
import { appKeys } from '../../queries/apps'
import { useApiMutation } from '../../queries/useApiMutation'

interface Suggestion {
  current?: string
  suggestion?: { framework: string; command: string; evidence: string }
}

/** MigrationSuggest offers the pre-deploy command the repository calls for. */
export function MigrationSuggest({ appName }: { appName: string }) {
  const { t } = useTranslation('predeploySuggest')
  const url = `/api/v1/apps/${encodeURIComponent(appName)}/predeploy-suggestion`
  const key = ['predeploy-suggestion', appName] as const
  const options = { fallbackMessage: t('failed') }
  const query = useQuery({
    queryKey: key,
    queryFn: () => apiRequest<Suggestion>(url, options),
    retry: false,
  })
  const apply = useApiMutation({
    fn: (command: string) =>
      apiRequest<Suggestion>(url, {
        ...options,
        method: 'POST',
        body: { command },
      }),
    invalidate: [key, appKeys.detail(appName)],
  })
  const found = query.data?.suggestion
  if (!found || query.data?.current) return null
  return (
    <div className="space-y-2 rounded-lg border border-border p-4 text-sm">
      <p className="font-medium">{t('title', { evidence: found.evidence })}</p>
      <code className="block font-mono">{found.command}</code>
      <p className="text-muted-foreground">{t('hint')}</p>
      <Button
        type="button"
        size="sm"
        disabled={apply.isPending}
        onClick={() => {
          apply.mutate(found.command)
        }}
      >
        {t('use')}
      </Button>
      {apply.error ? <ApiErrorAlert error={apply.error} /> : null}
    </div>
  )
}

// ref: fdc5b6464918
