import { LoadError } from '@/components/LoadError'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { spendCapHistoryQueryOptions } from '../../queries/spendCap'
import { RelativeTime } from '../kit/RelativeTime'

const KINDS = [
  'threshold',
  'enforced',
  'released',
  'rollover',
  'configured',
  'cleared',
] as const
type Kind = (typeof KINDS)[number]

function isKind(k: string): k is Kind {
  return (KINDS as readonly string[]).includes(k)
}

/** BudgetHistory lists what the budget did this and earlier months. */
export function BudgetHistory({
  appName,
  onEdit,
}: {
  appName: string
  onEdit?: () => void
}) {
  const { t } = useTranslation('budget')
  const { data, isError, error, refetch } = useQuery(
    spendCapHistoryQueryOptions(appName),
  )
  return (
    <section aria-labelledby="budget-history-title" className="space-y-2">
      <h3 id="budget-history-title" className="text-sm font-medium">
        {t('history.title')}
      </h3>
      {isError ? (
        <LoadError
          title={t('history.loadError')}
          error={error}
          onRetry={() => void refetch()}
        />
      ) : data && data.length === 0 ? (
        <div className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
          <span>{t('history.empty')}</span>
          {onEdit ? (
            <Button type="button" size="xs" variant="outline" onClick={onEdit}>
              {t('actions.edit')}
            </Button>
          ) : null}
        </div>
      ) : (
        <ul className="divide-y divide-border text-sm">
          {(data ?? []).map((e) => (
            <li
              key={e.id}
              className="flex flex-wrap items-baseline justify-between gap-x-4 py-1.5"
            >
              <span className="min-w-0">
                <span className="font-medium">
                  {isKind(e.kind) ? t(`history.kind.${e.kind}`) : e.kind}
                </span>
                <span className="ml-2 text-muted-foreground">{e.detail}</span>
              </span>
              <span className="text-xs text-muted-foreground">
                <RelativeTime at={e.at} />
              </span>
            </li>
          ))}
        </ul>
      )}
    </section>
  )
}
