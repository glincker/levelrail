import { TruncatedText } from '@/components/ui/TruncatedText'
import { useUntypedNamespaceT } from '../../i18n/untypedNamespaceT'
import { useDeliveryFailures } from '../../queries/deliveryFailures'
import type { DeliveryWindow } from '../../queries/deliveryMetrics'

/** Why this app's deploys failed over the selected window; nothing when none did. */
export function DeliveryFailuresCard({
  app,
  window,
}: {
  app: string
  window: DeliveryWindow
}) {
  const t = useUntypedNamespaceT('deliveryFailures')
  const { data, error } = useDeliveryFailures(app, window)
  if (error) {
    return <p className="text-xs text-muted-foreground">{t('loadError')}</p>
  }
  const reasons = data?.reasons ?? []
  if (!data || reasons.length === 0) return null

  const max = Math.max(...reasons.map((r) => r.count))
  return (
    <section
      aria-label={t('title')}
      className="space-y-2 rounded-lg border border-border p-3"
    >
      <h3 className="text-sm font-medium">{t('title')}</h3>
      <p className="text-xs text-muted-foreground">
        {t('total', { count: data.total })}
        {data.truncated ? ` ${t('truncated')}` : null}
      </p>
      <ul className="space-y-1">
        {reasons.map((r) => (
          <li key={r.code} className="flex items-center gap-2 text-xs">
            <TruncatedText
              as="code"
              text={r.code === 'other' ? t('other') : r.code}
              className="w-48 shrink-0 font-mono"
            />
            <progress
              className="h-1.5 min-w-0 flex-1 accent-destructive"
              value={r.count}
              max={max}
              aria-hidden="true"
            />
            <span className="w-8 text-right tabular-nums">{r.count}</span>
          </li>
        ))}
      </ul>
    </section>
  )
}
