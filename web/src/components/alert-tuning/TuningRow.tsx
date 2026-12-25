import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { formatDateTime } from '@/lib/formatDate'
import {
  useBacktest,
  type TuningChange,
  type TuningRow as Row,
} from '@/queries/alertTuning'
import { BacktestChart } from './BacktestChart'
import { limitChange, useLimitText } from './limitText'

function RowChart({ row }: { row: Row }) {
  const { t } = useTranslation('alertTuning')
  const limit = row.suggestion ?? row.current
  const test = useBacktest(
    row.app ?? '',
    row.rule_id,
    limit
      ? { threshold: limit.threshold, for_duration: limit.for_duration }
      : null,
  )
  if (test.error)
    return (
      <p role="alert" className="text-sm text-destructive">
        {test.error.message}
      </p>
    )
  if (test.data?.testable) return <BacktestChart test={test.data} />
  return (
    <p role="status" className="text-sm text-muted-foreground">
      {t(test.isLoading ? 'rule.testing' : 'rule.cannotTest')}
    </p>
  )
}

export function TuningRow({
  row,
  days,
  checked,
  busy,
  onCheck,
  onChange,
}: {
  row: Row
  days: number
  checked: boolean
  busy: boolean
  onCheck: (checked: boolean) => void
  onChange: (change: TuningChange) => void
}) {
  const { t } = useTranslation('alertTuning')
  const limitText = useLimitText()
  const [open, setOpen] = useState(false)
  const change = limitChange(row)
  const chartId = `tuning-chart-${row.rule_id}`
  return (
    <li className="space-y-3 rounded-lg border border-border p-3">
      <div className="flex items-start gap-3">
        {change ? (
          <Checkbox
            className="mt-0.5"
            checked={checked}
            disabled={busy}
            aria-label={t('row.select', { name: row.rule_name })}
            onCheckedChange={(v) => {
              onCheck(v)
            }}
          />
        ) : null}
        <div className="min-w-0 flex-1 space-y-1">
          <div className="flex flex-wrap items-center gap-2">
            <TruncatedText
              text={row.rule_name}
              className="max-w-xs text-sm font-medium"
            />
            <Badge variant="warning">{t(`finding.${row.finding}`)}</Badge>
            {row.app ? (
              <TruncatedText
                text={row.app}
                className="max-w-40 text-xs text-muted-foreground"
              />
            ) : null}
          </div>
          <p className="text-sm text-muted-foreground">
            {t(`reason.${row.finding}`, { days, total: row.firings })}
          </p>
          {row.suggestion ? (
            <p className="text-sm">
              {t(
                row.suggestion.at_least ? 'row.suggestAtLeast' : 'row.suggest',
                {
                  old: limitText(row, row.current),
                  new: limitText(row, row.suggestion),
                  now: row.suggestion.firings_now,
                  then: row.suggestion.firings_then,
                },
              )}
            </p>
          ) : null}
          {row.last_fired_at ? (
            <p className="text-xs text-muted-foreground">
              {t('row.lastFired', {
                date: formatDateTime(new Date(row.last_fired_at)),
              })}
            </p>
          ) : null}
        </div>
      </div>
      <div className="flex flex-wrap gap-2">
        {change ? (
          <Button
            type="button"
            size="sm"
            disabled={busy}
            onClick={() => {
              onChange(change)
            }}
          >
            {t('row.apply')}
          </Button>
        ) : null}
        {row.actions.includes('end_mute') ? (
          <Button
            type="button"
            size="sm"
            variant="outline"
            disabled={busy}
            onClick={() => {
              onChange({
                rule_id: row.rule_id,
                action: 'end_mute',
                silence_id: row.silence_id,
              })
            }}
          >
            {t('row.endMute')}
          </Button>
        ) : null}
        {row.actions.includes('remove') ? (
          <Button
            type="button"
            size="sm"
            variant="destructive"
            disabled={busy}
            onClick={() => {
              onChange({
                rule_id: row.rule_id,
                action: 'remove',
                confirm_name: row.rule_name,
              })
            }}
          >
            {t('row.remove')}
          </Button>
        ) : null}
        {row.testable && row.app ? (
          <Button
            type="button"
            size="sm"
            variant="outline"
            aria-expanded={open}
            aria-controls={chartId}
            onClick={() => {
              setOpen(!open)
            }}
          >
            {t(open ? 'row.hideChart' : 'row.showChart')}
          </Button>
        ) : null}
        {row.app && row.finding !== 'target_gone' ? (
          <Button
            size="sm"
            variant="outline"
            render={<Link to="/apps/$name/alerts" params={{ name: row.app }} />}
          >
            {t(row.finding === 'no_channel' ? 'row.setChannel' : 'row.look')}
          </Button>
        ) : null}
      </div>
      <div id={chartId} hidden={!open}>
        {open ? <RowChart row={row} /> : null}
      </div>
    </li>
  )
}

// ref: 48f633dbf8df
