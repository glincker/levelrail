import { useTranslation } from 'react-i18next'
import { formatMicros } from '@/lib/providerHub'
import type { SpendSummaryRow } from '@/queries/spendBudgets'

// Explains the committed total: which servers make it up, and what it leaves out.
export function SpendBudgetServers({
  row,
}: Readonly<{ row: SpendSummaryRow | undefined }>) {
  const { t, i18n } = useTranslation('hubs', {
    keyPrefix: 'providerHub.budgetCard',
  })
  if (!row) return null
  return (
    <div className="space-y-1 text-xs text-muted-foreground">
      {row.serversRestricted ? <p>{t('serversRestricted')}</p> : null}
      {row.unpricedServers > 0 ? (
        <p>{t('unpriced', { total: row.unpricedServers })}</p>
      ) : null}
      {row.servers.length > 0 ? (
        <details>
          <summary className="cursor-pointer">
            {t('servers', { total: row.servers.length })}
          </summary>
          <ul className="mt-1 max-h-40 space-y-1 overflow-y-auto">
            {row.servers.map((s) => (
              <li key={s.id} className="flex flex-wrap justify-between gap-x-3">
                <span className="break-all">
                  <span className="font-medium text-foreground">{s.name}</span>{' '}
                  {s.size}
                </span>
                {s.priceMicros > 0 ? (
                  <span className="tabular-nums">
                    {t('serverPrice', {
                      price: formatMicros(s.priceMicros, s.currency, {
                        locale: i18n.language,
                      }),
                    })}
                  </span>
                ) : null}
              </li>
            ))}
          </ul>
        </details>
      ) : null}
    </div>
  )
}

// ref: 8610b04c1640
