import { useTranslation } from 'react-i18next'
import { TruncatedText } from '@/components/ui/TruncatedText'
import type {
  BulkItemResult,
  BulkItemStatus,
  SkipReason,
} from '../../lib/databasesFilter'

const STATUS_STYLE: Record<BulkItemStatus, string> = {
  planned: 'text-foreground',
  ok: 'text-tone-success',
  skipped: 'text-tone-warning',
  denied: 'text-destructive',
  protected: 'text-tone-warning',
  notFound: 'text-destructive',
  error: 'text-destructive',
}

// Failures first, successes last; ties keep the plan order.
function rank(status: BulkItemStatus): number {
  if (status === 'ok') return 2
  return status === 'planned' || status === 'skipped' ? 1 : 0
}

/** BulkResultList shows one row per database: its name, status and reason. */
export function BulkResultList({ results }: { results: BulkItemResult[] }) {
  const { t } = useTranslation('databases')
  return (
    <ul className="max-h-64 divide-y divide-border overflow-auto rounded-md border border-border text-sm">
      {results
        .toSorted((a, b) => rank(a.status) - rank(b.status))
        .map((r) => (
          <li key={r.name} className="flex items-baseline gap-2 px-3 py-1.5">
            <TruncatedText
              as="span"
              text={r.name}
              className="min-w-0 flex-1 truncate font-medium"
            />
            <span className={STATUS_STYLE[r.status]}>
              {t(`bulk.result.${r.status}`)}
            </span>
            {r.reason ? (
              <TruncatedText
                as="span"
                text={
                  r.status === 'skipped'
                    ? t(`bulk.skip.${r.reason as SkipReason}`)
                    : r.reason
                }
                className="max-w-[45%] truncate text-xs text-muted-foreground"
              />
            ) : null}
          </li>
        ))}
    </ul>
  )
}

// ref: 8cb5869c35a9
