import { useId } from 'react'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Checkbox } from '@/components/ui/checkbox'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { RelativeTime } from '@/components/kit/RelativeTime'
import { cn } from '@/lib/utils'
import {
  canSend,
  needsPick,
  type ItemResult,
  type RecoveryItem,
} from '../../lib/outageRecovery'

const WARNING_STATUS = ['interrupted', 'missed', 'container_not_running']

const RESULT_TONE: Record<ItemResult['state'], string> = {
  sending: 'text-foreground',
  started: 'text-tone-success',
  refused: 'text-destructive',
  unclear: 'text-tone-warning',
  skipped: 'text-muted-foreground',
}

const PICK_REASONS = [
  'deploys',
  'starts_pipelines',
  'newer_deployment',
  'unknown',
  'build_error',
]

function PickLine({ item }: { item: RecoveryItem }) {
  const { t } = useTranslation('outageRecovery')
  const reasons = item.pick_reasons ?? []
  const known =
    reasons.length > 0 && reasons.every((r) => PICK_REASONS.includes(r))
  const text = known
    ? reasons.map((r) => t(`pickReason.${r}`)).join(' ')
    : (item.pick_text ?? t('pickReason.unknown'))
  return (
    <p className="text-xs text-tone-warning">
      {t('row.needsPick')} {text}
    </p>
  )
}

function ResultLine({ result }: { result: ItemResult }) {
  const { t } = useTranslation('outageRecovery')
  return (
    <p className={cn('text-xs break-words', RESULT_TONE[result.state])}>
      {t(`result.${result.state}`)}
      {result.reason ? `: ${t(`skip.${result.reason}`)}` : null}
      {result.blocked
        ? ` (${t(`blocked.${result.blocked}`, { defaultValue: result.blocked })})`
        : null}
      {result.message ? `: ${result.message}` : null}
    </p>
  )
}

export function RecoveryRow({
  item,
  picked,
  sent,
  disabled,
  result,
  onPick,
}: {
  item: RecoveryItem
  picked: boolean
  sent?: 'started' | 'unclear'
  disabled: boolean
  result?: ItemResult
  onPick: (value: boolean) => void
}) {
  const { t } = useTranslation('outageRecovery')
  const nameId = useId()
  const sendable = canSend(item)
  return (
    <li className="flex gap-3 px-3 py-2">
      <Checkbox
        className="mt-0.5"
        checked={picked}
        disabled={disabled || !sendable || sent !== undefined}
        aria-labelledby={nameId}
        onCheckedChange={(value) => {
          onPick(value === true)
        }}
      />
      <div className="min-w-0 flex-1 space-y-1">
        <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
          <span id={nameId} className="font-mono text-sm break-all">
            {item.name}
          </span>
          <span
            className={cn(
              'text-xs font-medium',
              WARNING_STATUS.includes(item.status)
                ? 'text-tone-warning'
                : 'text-destructive',
            )}
          >
            {t(`status.${item.status}`, { defaultValue: item.status })}
          </span>
          <span className="text-xs text-muted-foreground">
            <RelativeTime at={item.failed_at} />
          </span>
          {item.failures > 1 ? (
            <span className="text-xs text-muted-foreground">
              {t('row.attempts', { count: item.failures })}
            </span>
          ) : null}
          {item.side_effects.map((effect) => (
            <Badge
              key={effect}
              variant="muted"
              className={cn(
                (effect === 'deploys' || effect === 'starts_pipelines') &&
                  'text-tone-warning',
              )}
            >
              {t(`effect.${effect}`, { defaultValue: t('effect.unknown') })}
            </Badge>
          ))}
        </div>
        {item.failure ? (
          <TruncatedText
            text={item.failure}
            className="text-xs text-muted-foreground"
          />
        ) : null}
        {sendable && needsPick(item) ? <PickLine item={item} /> : null}
        {!sendable ? (
          <p className="text-xs text-tone-warning">
            {t(`blocked.${item.blocked ?? 'unavailable'}`, {
              defaultValue: item.blocked_text ?? t('blocked.unavailable'),
            })}
            {item.blocked === 'unavailable' && item.blocked_text
              ? `: ${item.blocked_text}`
              : null}
          </p>
        ) : null}
        {result ? <ResultLine result={result} /> : null}
        {!result && sent ? (
          <p className="text-xs text-tone-warning">{t(`sent.${sent}`)}</p>
        ) : null}
      </div>
    </li>
  )
}

// ref: 01f1fe9dd4ec
