import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { formatDateTime } from '@/lib/formatDate'
import type {
  RecoveryOutcomeData,
  RecoveryResult,
} from '../../queries/rehydrate'

const RESULTS: RecoveryResult[] = [
  'recovered',
  'not_recovered',
  'no_backup',
  'unknown',
  'nothing_to_recover',
]

export function RecoveryOutcome({ outcome }: { outcome: RecoveryOutcomeData }) {
  const { t } = useTranslation('dataRecovery')
  if (outcome.items.length === 0) return null
  return (
    <section
      aria-label={t('outcome.title')}
      className="mb-4 border-b border-border pb-3 text-sm"
    >
      <h3 className="font-medium">
        {t(outcome.final ? 'outcome.title' : 'outcome.titleRunning')}
      </h3>
      <div className="mt-2 flex flex-wrap gap-2">
        {RESULTS.filter((r) => outcome[r] > 0).map((r) => (
          <Badge key={r} variant="outline">
            {t(`outcome.${r}`)}: {outcome[r]}
          </Badge>
        ))}
      </div>
      <ul className="mt-2 space-y-1">
        {outcome.items.map((it) => (
          <li key={it.id} className="flex flex-wrap gap-x-2">
            <span className="font-medium">{t(`outcome.${it.result}`)}</span>
            <TruncatedText as="span" text={it.id} />
            <span className="text-muted-foreground">
              {it.result === 'recovered'
                ? it.data_as_of
                  ? t('outcome.dataAsOf', {
                      time: formatDateTime(it.data_as_of),
                    })
                  : t('outcome.timeUnknown')
                : it.reason
                  ? t(`outcome.reason.${it.reason}`)
                  : null}
            </span>
          </li>
        ))}
      </ul>
      {outcome.recovered > 0 ? (
        <p className="mt-2 text-xs text-muted-foreground">
          {t('outcome.unchecked')}
        </p>
      ) : null}
    </section>
  )
}

// ref: ceabc578ab40
