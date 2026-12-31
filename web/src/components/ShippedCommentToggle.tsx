import { LoadError } from '@/components/LoadError'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Switch } from '@/components/ui/switch'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { ApiError, readErrorMessage } from '@/lib/apiError'

async function request(appName: string, enabled?: boolean) {
  const res = await fetch(
    `/api/v1/apps/${encodeURIComponent(appName)}/shipped-comments`,
    enabled === undefined
      ? undefined
      : {
          method: 'PUT',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ enabled }),
        },
  )
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `shipped comments failed: ${res.status}`),
    )
  }
  return (await res.json()) as { enabled: boolean }
}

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
