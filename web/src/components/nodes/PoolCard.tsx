import { LoadError } from '@/components/LoadError'
import { isHiddenError } from '@/lib/attentionIncomplete'
import { useTranslation } from 'react-i18next'
import { useOnScreen } from '../../hooks/useOnScreen'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { formatBytes } from '@/lib/format'
import { useScrubPool, useStoragePools } from '../../queries/storagePools'

// ZFS and Btrfs pools of one server; hidden when there are none.
export function PoolCard({ nodeId }: Readonly<{ nodeId: string }>) {
  const { t } = useTranslation('storagePools')
  const [ref, onScreen] = useOnScreen()
  const { data, error, refetch } = useStoragePools(nodeId, onScreen)
  const scrub = useScrubPool(nodeId)
  if (error && !data && !isHiddenError(error)) {
    return (
      <section ref={ref} className="rounded-lg border border-border p-4">
        <LoadError
          title={t('title')}
          error={error}
          onRetry={() => void refetch()}
        />
      </section>
    )
  }
  if (!data || data.pools.length === 0) return null

  return (
    <section ref={ref} className="rounded-lg border border-border p-4">
      <h3 className="text-sm font-medium">{t('title')}</h3>
      <ul className="mt-3 divide-y divide-border">
        {data.pools.map((p) => (
          <li key={p.name} className="space-y-1 py-3">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <p className="flex items-center gap-2 text-sm">
                <span className="font-mono">{p.name}</span>
                <Badge variant="muted">{p.kind}</Badge>
                <span
                  className={
                    p.errors > 0 || (p.state !== 'ONLINE' && p.state !== 'ok')
                      ? 'text-tone-danger'
                      : ''
                  }
                >
                  {p.state}
                </span>
              </p>
              <Button
                size="sm"
                variant="outline"
                disabled={scrub.isPending}
                onClick={() => scrub.mutate(p)}
              >
                {t('scrub')}
              </Button>
            </div>
            <p className="text-xs text-muted-foreground">
              {formatBytes(p.used_bytes)} / {formatBytes(p.size_bytes)} ·{' '}
              {t('errors', { n: p.errors })}
            </p>
            {p.scrub ? (
              <p className="text-xs text-muted-foreground">{p.scrub}</p>
            ) : null}
          </li>
        ))}
      </ul>
      {scrub.isError ? (
        <p role="alert" className="text-tone-danger text-xs">
          {scrub.error.message}
        </p>
      ) : null}
    </section>
  )
}

// ref: 9616290eaaa8
