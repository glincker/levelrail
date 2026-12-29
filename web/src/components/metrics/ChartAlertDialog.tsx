import { useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from '@tanstack/react-router'
import { Button } from '@/components/ui/button'
import { DurationInput } from '@/components/ui/duration-input'
import { Field, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { toast } from '@/components/ui/toast'
import { useAlertRules, useCreateAlertRule } from '../../queries/alerts'
import { useNotificationChannelsOptional } from '../../queries/notificationChannels'
import { ApiError } from '../../lib/apiError'
import { GO_DURATION_REGEX } from '@/lib/alertRuleForm'
import { formatDateTime } from '@/lib/formatDate'
import { formatMetricValue } from '@/lib/metricChart'
import {
  ALERT_UNIT_SIZE,
  countCrossings,
  suggestThreshold,
  THRESHOLD_SUGGESTION,
  type ChartAlertMetric,
  type SamplePoint,
} from '@/lib/suggestThreshold'
import type { AlertRule } from '../../types/alerts'

export interface ChartAlertSnapshot {
  appName: string
  metric: ChartAlertMetric
  points: readonly SamplePoint[]
  from: Date
  to: Date
  memoryLimit?: number
  /** Built-in CPU alert line, when there is one. */
  platformPercent?: number
}

// unclear: no usable answer to the create. unread: the rules could not be re-read.
type Outcome =
  | { state: 'idle' | 'unclear' | 'unread' }
  | { state: 'refused'; message: string }

const NO_CHANNEL = 'none'

export function ChartAlertDialog({
  snapshot,
  onClose,
}: {
  snapshot: ChartAlertSnapshot
  onClose: () => void
}) {
  const { appName, metric, points, from, to, memoryLimit } = snapshot
  const { t } = useTranslation('observability')
  const rules = useAlertRules(appName)
  const create = useCreateAlertRule(appName)
  const channelsQuery = useNotificationChannelsOptional()
  const channels = channelsQuery.data ?? []

  const [suggestion] = useState(() =>
    suggestThreshold({
      metric,
      points,
      rangeMs: to.getTime() - from.getTime(),
      memoryLimit,
    }),
  )
  const [limit, setLimit] = useState(
    suggestion.reason === null ? String(suggestion.limit) : '',
  )
  const [duration, setDuration] = useState(THRESHOLD_SUGGESTION.forDuration)
  const [picked, setPicked] = useState<string>()
  const [outcome, setOutcome] = useState<Outcome>({ state: 'idle' })
  const [busy, setBusy] = useState(false)
  const busyRef = useRef(false)

  const channelId = picked ?? channels[0]?.id ?? NO_CHANNEL
  const isMemory = metric === 'memory_usage_bytes'
  const size = ALERT_UNIT_SIZE[metric]
  const format = (v: number) => formatMetricValue(isMemory ? 'bytes' : 'cpu', v)
  const entered = limit.trim() === '' ? NaN : Number(limit)
  const threshold =
    entered > 0 ? Math.round(entered * size * 1000) / 1000 : null
  const durationOk = duration === '' || GO_DURATION_REGEX.test(duration)

  const twinsIn = (list: AlertRule[] | undefined) =>
    (list ?? []).filter((r) => r.kind === 'threshold' && r.metric === metric)
  const twins = twinsIn(rules.data)
  const denied = rules.error instanceof ApiError && rules.error.status === 403
  const canCreate =
    rules.isSuccess &&
    twins.length === 0 &&
    outcome.state !== 'unread' &&
    threshold !== null &&
    durationOk

  async function reread() {
    const fresh = await rules.refetch()
    setOutcome({ state: fresh.isError ? 'unread' : 'idle' })
  }

  async function submit() {
    if (busyRef.current || !canCreate) return
    busyRef.current = true
    setBusy(true)
    setOutcome({ state: 'idle' })
    try {
      // Someone else may have added the same rule since the dialog opened.
      const fresh = await rules.refetch()
      if (fresh.isError) {
        setOutcome({ state: 'unread' })
        return
      }
      if (twinsIn(fresh.data).length > 0) return
      const name = `${appName}-${metric.replace(/_/g, '-')}`
      await create.mutateAsync({
        name,
        kind: 'threshold',
        metric,
        comparator: '>',
        threshold,
        for_duration: duration || undefined,
        channel_id: channelId === NO_CHANNEL ? undefined : channelId,
        enabled: true,
      })
      toast.add({
        title: t('chartAlert.created', { name }),
        type: 'success',
      })
      onClose()
    } catch (error) {
      if (
        error instanceof ApiError &&
        (error.status < 500 || error.status === 501)
      ) {
        setOutcome({
          state: 'refused',
          message:
            error.status === 403 ? t('chartAlert.noPermission') : error.message,
        })
        return
      }
      const after = await rules.refetch()
      setOutcome({ state: after.isError ? 'unread' : 'unclear' })
    } finally {
      busyRef.current = false
      setBusy(false)
    }
  }

  const explanation = () => {
    const range = { from: formatDateTime(from), to: formatDateTime(to) }
    if (suggestion.reason !== null) {
      return t(`chartAlert.none.${suggestion.reason}`, {
        ...range,
        points: suggestion.count,
        min: THRESHOLD_SUGGESTION.minPoints,
        minutes: Math.round(THRESHOLD_SUGGESTION.minRangeMs / 60_000),
      })
    }
    const values = {
      ...range,
      highest: format(suggestion.highest),
      limit: format(suggestion.limit * size),
    }
    return suggestion.memoryLimit === undefined
      ? t('chartAlert.found', {
          ...values,
          headroom: THRESHOLD_SUGGESTION.headroomPercent,
        })
      : t('chartAlert.capped', {
          ...values,
          cap: THRESHOLD_SUGGESTION.memoryCapPercent,
          memoryLimit: format(suggestion.memoryLimit),
        })
  }

  const status =
    outcome.state === 'refused'
      ? outcome.message
      : outcome.state === 'unclear' && twins.length > 0
        ? t('chartAlert.foundAfter')
        : outcome.state !== 'idle'
          ? t(`chartAlert.${outcome.state}`)
          : rules.isLoading
            ? t('chartAlert.checking')
            : ''

  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
      size="sm"
      title={t(isMemory ? 'chartAlert.titleMemory' : 'chartAlert.titleCpu', {
        app: appName,
      })}
      focusBody
    >
      <form
        className="space-y-3"
        noValidate
        onSubmit={(e) => {
          e.preventDefault()
          void submit()
        }}
      >
        {rules.isError ? (
          <div role="alert" className="flex flex-wrap items-center gap-2">
            <p role="alert" className="text-sm text-destructive">
              {denied
                ? t('chartAlert.noPermission')
                : t('chartAlert.rulesError', { message: rules.error.message })}
            </p>
            {denied ? null : (
              <Button
                type="button"
                size="sm"
                variant="outline"
                onClick={() => void reread()}
              >
                {t('chartAlert.checkAgain')}
              </Button>
            )}
          </div>
        ) : null}

        {twins.length > 0 ? (
          <div className="space-y-2 text-sm">
            <p>{t('chartAlert.exists')}</p>
            <ul className="space-y-1">
              {twins.map((r) => (
                <li key={r.id}>
                  {t(
                    r.enabled
                      ? 'chartAlert.existingRule'
                      : 'chartAlert.existingDisabled',
                    {
                      name: r.name,
                      comparator: r.comparator ?? '>',
                      limit: format(r.threshold),
                    },
                  )}
                </li>
              ))}
            </ul>
            <Link
              to="/apps/$name/alerts"
              params={{ name: appName }}
              className="underline"
            >
              {t('chartAlert.openAlerts')}
            </Link>
          </div>
        ) : (
          <>
            <p className="text-sm text-muted-foreground">{explanation()}</p>
            {isMemory ? (
              <p className="text-sm text-muted-foreground">
                {t('chartAlert.replicaNote')}
              </p>
            ) : null}
            {snapshot.platformPercent !== undefined ? (
              <p className="text-sm text-muted-foreground">
                {t('chartAlert.platform', {
                  percent: snapshot.platformPercent,
                })}
              </p>
            ) : null}
            <div className="flex flex-wrap gap-3">
              <Field className="w-40">
                <FieldLabel htmlFor="chart-alert-limit">
                  {t(
                    isMemory ? 'chartAlert.limitMemory' : 'chartAlert.limitCpu',
                  )}
                </FieldLabel>
                <Input
                  id="chart-alert-limit"
                  type="number"
                  step="any"
                  min="0"
                  value={limit}
                  onChange={(e) => setLimit(e.target.value)}
                />
              </Field>
              <Field className="min-w-0 flex-1">
                <FieldLabel htmlFor="chart-alert-duration">
                  {t('chartAlert.duration')}
                </FieldLabel>
                <DurationInput
                  id="chart-alert-duration"
                  value={duration}
                  onChange={setDuration}
                />
              </Field>
            </div>
            <p role="status" className="text-sm text-muted-foreground">
              {threshold === null
                ? t('chartAlert.enterLimit')
                : t('chartAlert.crossings', {
                    times: countCrossings(points, threshold),
                  })}
            </p>
            {channels.length > 0 ? (
              <Field>
                <FieldLabel htmlFor="chart-alert-channel">
                  {t('chartAlert.channel')}
                </FieldLabel>
                <Select
                  value={channelId}
                  onValueChange={(v) => setPicked(v ?? NO_CHANNEL)}
                >
                  <SelectTrigger id="chart-alert-channel" className="w-full">
                    <SelectValue>
                      {channels.find((c) => c.id === channelId)?.name ??
                        t('chartAlert.noChannelOption')}
                    </SelectValue>
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value={NO_CHANNEL}>
                      {t('chartAlert.noChannelOption')}
                    </SelectItem>
                    {channels.map((c) => (
                      <SelectItem key={c.id} value={c.id}>
                        {c.name}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </Field>
            ) : null}
            {!channelsQuery.isLoading && channelId === NO_CHANNEL ? (
              <p className="text-sm">
                {channelsQuery.isError
                  ? t('chartAlert.channelsUnknown')
                  : t('chartAlert.nobody')}{' '}
                <Link
                  to="/settings/notification-channels"
                  className="underline"
                >
                  {t('chartAlert.channelsLink')}
                </Link>
              </p>
            ) : null}
          </>
        )}

        <ModalFooter status={<span role="status">{status}</span>}>
          <Button type="button" variant="outline" onClick={onClose}>
            {t('chartAlert.close')}
          </Button>
          {outcome.state === 'unread' && !rules.isError ? (
            <Button
              type="button"
              variant="outline"
              onClick={() => void reread()}
            >
              {t('chartAlert.checkAgain')}
            </Button>
          ) : null}
          {twins.length === 0 ? (
            <Button type="submit" disabled={!canCreate || busy}>
              {busy ? t('chartAlert.creating') : t('chartAlert.create')}
            </Button>
          ) : null}
        </ModalFooter>
      </form>
    </ModalShell>
  )
}

// ref: 32c0b2f068cd
