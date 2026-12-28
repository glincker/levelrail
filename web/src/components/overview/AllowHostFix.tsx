import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { ApiErrorAlert } from '@/components/ApiErrorAlert'
import { Button } from '@/components/ui/button'
import { apiRequest } from '../../lib/apiRequest'
import { appKeys } from '../../queries/apps'
import { useApiMutation } from '../../queries/useApiMutation'
import { RepoFixPanel } from '../deployDetail/RepoFixPanel'

interface AllowHost {
  host?: string
  action: 'env' | 'repo_fix' | 'manual' | 'none'
  variable?: string
  deploy_id?: string
  applied?: boolean
}

/** AllowHostFix offers to allow the domain the running app refuses. */
export function AllowHostFix({ appName }: { appName: string }) {
  const { t } = useTranslation('allowHost')
  const url = `/api/v1/apps/${encodeURIComponent(appName)}/allow-host`
  const key = ['allow-host', appName] as const
  const query = useQuery({
    queryKey: key,
    queryFn: () => apiRequest<AllowHost>(url, { fallbackMessage: t('failed') }),
    retry: false,
  })
  const apply = useApiMutation({
    fn: () =>
      apiRequest<AllowHost>(url, {
        method: 'POST',
        fallbackMessage: t('failed'),
      }),
    invalidate: [key, appKeys.detail(appName)],
  })
  const data = query.data
  if (apply.isSuccess) return <p className="mt-2 text-sm">{t('applied')}</p>
  if (data?.action === 'repo_fix' && data.deploy_id) {
    return <RepoFixPanel appName={appName} deployId={data.deploy_id} />
  }
  if (data?.action !== 'env') return null
  return (
    <div className="mt-2 space-y-1">
      <Button
        type="button"
        size="sm"
        disabled={apply.isPending}
        onClick={() => {
          apply.mutate()
        }}
      >
        {t('add', { host: data.host, variable: data.variable })}
      </Button>
      {apply.error ? <ApiErrorAlert error={apply.error} /> : null}
    </div>
  )
}

// ref: 4d8b65807657
