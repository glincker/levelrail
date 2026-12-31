import { LoadError } from '@/components/LoadError'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { ApiErrorAlert } from '@/components/ApiErrorAlert'
import { Button } from '@/components/ui/button'
import { apiRequest } from '../../lib/apiRequest'
import { useApiMutation } from '../../queries/useApiMutation'

interface PortMapping {
  enabled: boolean
  method?: string
  ports?: number[]
  internal_ip: string
  gateway: string
  wanted: number[]
  last_error?: string
}

const KEY = ['port-mapping'] as const
const BASE = '/api/v1/network/port-mapping'
const options = { fallbackMessage: 'router ports' }

export function RouterPortsCard() {
  const { t } = useTranslation('routerPorts')
  const state = useQuery({
    queryKey: KEY,
    queryFn: () => apiRequest<PortMapping>(BASE, options),
  })
  const open = useApiMutation({
    fn: () =>
      apiRequest(BASE, {
        ...options,
        method: 'POST',
        body: { confirm: true },
      }),
    invalidate: [KEY],
  })
  const close = useApiMutation({
    fn: () => apiRequest(BASE, { ...options, method: 'DELETE' }),
    invalidate: [KEY],
  })
  const data = state.data
  if (state.isError && !data) {
    return (
      <LoadError error={state.error} onRetry={() => void state.refetch()} />
    )
  }
  if (!data) return null
  const ports = (data.enabled ? (data.ports ?? []) : data.wanted).join(', ')
  return (
    <section className="space-y-2 rounded-lg border p-4 text-sm">
      <h2 className="font-medium">{t('title')}</h2>
      <p className="text-muted-foreground">
        {data.enabled
          ? t('on', { ports, ip: data.internal_ip })
          : t('off', { ports, ip: data.internal_ip })}
      </p>
      {data.last_error ? <p role="alert">{data.last_error}</p> : null}
      {open.error ? (
        <>
          <ApiErrorAlert error={open.error} />
          <p>
            {t('manual', {
              ports,
              ip: data.internal_ip,
              gateway: data.gateway,
            })}
          </p>
        </>
      ) : null}
      <Button
        type="button"
        size="sm"
        variant={data.enabled ? 'outline' : 'default'}
        disabled={open.isPending || close.isPending}
        onClick={() => {
          if (data.enabled) close.mutate(undefined)
          else open.mutate(undefined)
        }}
      >
        {data.enabled ? t('close') : t('open')}
      </Button>
    </section>
  )
}

// ref: 453d2f8d0adb
