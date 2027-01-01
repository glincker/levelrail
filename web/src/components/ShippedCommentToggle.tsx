import { LoadError } from '@/components/LoadError'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Switch } from '@/components/ui/switch'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { ApiError } from '@/lib/apiError'
import { apiRequest } from '@/lib/apiRequest'

const request = (appName: string, enabled?: boolean) =>
  apiRequest<{ enabled: boolean }>(
    `/api/v1/apps/${encodeURIComponent(appName)}/shipped-comments`,
    {
      method: enabled === undefined ? undefined : 'PUT',
      body: enabled === undefined ? undefined : { enabled },
      fallbackMessage: 'shipped comments failed',
    },
  )

export function ShippedCommentToggle({ appName }: { appName: string }) {
  const t = useUntypedNamespaceT('shippedComments')
  const queryClient = useQueryClient()
  const queryKey = ['shipped-comments', appName]
  const setting = useQuery({
    queryKey,
    queryFn: () => request(appName),
    retry: false,
  })
  const save = useMutation<{ enabled: boolean }, ApiError, boolean>({
    mutationFn: (enabled) => request(appName, enabled),
    onSuccess: (data) => {
      queryClient.setQueryData(queryKey, data)
    },
  })

  return (
    <section className="flex flex-wrap items-start justify-between gap-3 rounded-lg border p-4">
      <div className="max-w-prose space-y-1">
        <h2 className="text-sm font-medium">{t('title')}</h2>
        <p className="text-sm text-muted-foreground">{t('help')}</p>
        {save.isError ? (
          <p role="alert" className="text-sm text-destructive">
            {save.error.message || t('error')}
          </p>
        ) : null}
        {setting.isError && !setting.data ? (
          <LoadError
            error={setting.error}
            onRetry={() => void setting.refetch()}
          />
        ) : null}
      </div>
      <Switch
        aria-label={t('label')}
        checked={setting.data?.enabled ?? false}
        disabled={!setting.data || save.isPending}
        onCheckedChange={(next) => {
          save.mutate(next)
        }}
      />
    </section>
  )
}

// ref: f7276fca7f81
