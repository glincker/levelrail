import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import type { IacPlanEstimate } from '../../queries/iac'
import { formatUsd } from '../../lib/assetsFormat'
import { formatSize } from '../../lib/format'

type Verdict = 'fits' | 'does_not_fit' | 'unknown'

const verdictVariant = {
  fits: 'success',
  does_not_fit: 'destructive',
  unknown: 'outline',
} as const

function toVerdict(v: string): Verdict {
  return v === 'fits' || v === 'does_not_fit' ? v : 'unknown'
}

function signedUsd(n: number): string {
  if (n === 0) return formatUsd(0)
  return `${n > 0 ? '+' : '-'}${formatUsd(Math.abs(n))}`
}

export default function IacEstimateCard({
  estimate,
}: {
  estimate: IacPlanEstimate
}) {
  const { t } = useTranslation('settingsIac')
  const { capacity } = estimate
  const verdict = toVerdict(capacity.verdict)
  // All-zero rows (unsized apps, no priced load) say nothing; the unsized line explains why.
  const costRows = (estimate.cost ?? []).filter(
    (c) => c.delta_usd !== 0 || c.before_usd !== 0 || c.after_usd !== 0,
  )

  return (
    <section
      aria-label={t('iacEstimate.title')}
      className="space-y-2 rounded-md border border-border p-3 text-sm"
    >
      <div className="flex flex-wrap items-center gap-2">
        <h3 className="font-medium text-foreground">
          {t('iacEstimate.title')}
        </h3>
        <Badge variant={verdictVariant[verdict]}>
          {t(`iacEstimate.verdict.${verdict}`)}
        </Badge>
        <span className="text-xs text-muted-foreground">
          {t('iacEstimate.added', {
            cpu: capacity.added_cpu_milli,
            memory: formatSize(capacity.added_memory_bytes),
          })}
        </span>
      </div>
      <p className="text-muted-foreground">{capacity.message}</p>
      {capacity.nodes?.length ? (
        <p className="text-xs text-muted-foreground">
          {t('iacEstimate.nodes', { names: capacity.nodes.join(', ') })}
        </p>
      ) : null}
      {costRows.length ? (
        <ul className="flex flex-wrap gap-2">
          {costRows.map((c) => (
            <li
              key={c.key}
              className="rounded-md border border-border px-2 py-1"
            >
              <span className="text-xs text-muted-foreground">{c.label}</span>{' '}
              <span className="font-medium text-foreground">
                {t('iacEstimate.perMonth', { amount: signedUsd(c.delta_usd) })}
              </span>
              <span className="block text-xs text-muted-foreground">
                {t('iacEstimate.fromTo', {
                  before: formatUsd(c.before_usd),
                  after: formatUsd(c.after_usd),
                })}
              </span>
            </li>
          ))}
        </ul>
      ) : null}
      {estimate.unsized?.length ? (
        <p className="text-xs text-muted-foreground">
          {t('iacEstimate.unsized', { names: estimate.unsized.join(', ') })}
        </p>
      ) : null}
      <p className="text-xs text-muted-foreground">{t('iacEstimate.note')}</p>
    </section>
  )
}

// ref: f6ddf0fd29d3
