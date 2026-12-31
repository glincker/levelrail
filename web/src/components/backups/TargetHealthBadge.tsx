import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { apiRequest } from '../../lib/apiRequest'
import { useApiMutation } from '../../queries/useApiMutation'

interface Probe {
  target_id: string
  healthy: boolean
  last_error?: string
  last_checked_at?: string
}

const URL = '/api/v1/backup-targets/probes'
const KEY = ['backup-target-probes'] as const

/** TargetHealthBadge shows the last scheduled check of one target and can rerun it. */
export function TargetHealthBadge({ targetId }: { targetId: string }) {
  const { t } = useTranslation('targetProbes')
  const probes = useQuery({
    queryKey: KEY,
    queryFn: ({ signal }) =>
      apiRequest<Probe[]>(URL, { fallbackMessage: t('failed'), signal }),
    retry: false,
  })
  const check = useApiMutation({
    fn: () =>
      apiRequest<Probe>(
        `/api/v1/backup-targets/${encodeURIComponent(targetId)}/check`,
        { fallbackMessage: t('failed'), method: 'POST' },
      ),
    invalidate: [KEY],
  })
  const probe = Array.isArray(probes.data)
    ? probes.data.find((p) => p.target_id === targetId)
    : undefined
  if (!probe) return null
  return (
    <div className="flex flex-wrap items-center gap-2 text-xs">
      <Badge
        variant={
          !probe.last_checked_at
            ? 'outline'
            : probe.healthy
              ? 'success'
              : 'warning'
        }
      >
        {!probe.last_checked_at
          ? t('unchecked')
          : probe.healthy
            ? t('ok')
            : t('down')}
      </Badge>
      {probe.last_error ? (
        <span className="text-muted-foreground">{probe.last_error}</span>
      ) : null}
      <Button
        type="button"
        size="sm"
        variant="ghost"
        disabled={check.isPending}
        onClick={() => {
          check.mutate()
        }}
      >
        {t('checkNow')}
      </Button>
    </div>
  )
}

// ref: 9d0026fb0e06
