import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { ApiErrorAlert } from '@/components/ApiErrorAlert'
import { Button } from '@/components/ui/button'
import { apiRequest } from '../../lib/apiRequest'
import { useApiMutation } from '../../queries/useApiMutation'

interface LanAddressReport {
  current: { ip: string }
  seen: { ip: string }
  moved: boolean
  steps: {
    id: 'pinned_address' | 'lan_dns' | 'lan_domain_record' | 'lan_open_sources'
    fixed: boolean
    count?: number
  }[]
}

const KEY = ['lan-address'] as const
const BASE = '/api/v1/network/lan-address'
const options = { fallbackMessage: 'LAN address' }

export function LanAddressNotice() {
  const { t } = useTranslation('lanAddress')
  const report = useQuery({
    queryKey: KEY,
    queryFn: () => apiRequest<LanAddressReport>(BASE, options),
  })
  const apply = useApiMutation({
    fn: (to: string) =>
      apiRequest(`${BASE}/apply`, {
        ...options,
        method: 'POST',
        body: { confirm: true, to },
      }),
    invalidate: [KEY],
  })
  const data = report.data
  if (!data?.moved) return null
  return (
    <section role="alert" className="space-y-2 rounded-lg border p-4 text-sm">
      <h2 className="font-medium">
        {t('title', { from: data.seen.ip, to: data.current.ip })}
      </h2>
      <ul className="list-disc space-y-1 pl-5">
        {data.steps.map((s) => (
          <li key={s.id}>
            {t(`steps.${s.id}`, { count: s.count ?? 0 })}{' '}
            <span className="text-muted-foreground">
              {s.fixed ? t('fixed') : t('manual')}
            </span>
          </li>
        ))}
      </ul>
      {apply.error ? <ApiErrorAlert error={apply.error} /> : null}
      <Button
        type="button"
        size="sm"
        disabled={apply.isPending}
        onClick={() => {
          apply.mutate(data.current.ip)
        }}
      >
        {t('apply')}
      </Button>
    </section>
  )
}

// ref: 0cefd3c567c3
