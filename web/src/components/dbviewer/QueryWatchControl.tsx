import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { BellGlassIcon, BellRingGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { NativeSelect } from '@/components/ui/native-select'
import { toast } from '@/components/ui/toast'
import type {
  DbQueryWatch,
  QueryWatchCondition,
} from '../../types/databaseViewer'
import { useUnwatchQuery, useWatchQuery } from '../../queries/databaseViewer'

const CONDITIONS: QueryWatchCondition[] = [
  'above',
  'below',
  'equals',
  'changes',
]

// Bell toggle plus an inline form for one saved query. The status line shows
// the last number and state, never the statement.
export function QueryWatchControl({
  databaseName,
  savedQueryId,
  watch,
}: {
  databaseName: string
  savedQueryId: string
  watch: DbQueryWatch | undefined
}) {
  const { t } = useTranslation('databases')
  const [open, setOpen] = useState(false)
  const [interval, setInterval] = useState(watch?.interval ?? '5m')
  const [condition, setCondition] = useState<QueryWatchCondition>(
    watch?.condition ?? 'above',
  )
  const [threshold, setThreshold] = useState(String(watch?.threshold ?? 0))
  // Saved watches load apart from the page, so the form follows the watch until the user edits it.
  const [edited, setEdited] = useState(false)
  const watchKey = watch
    ? `${watch.interval}|${watch.condition}|${String(watch.threshold)}`
    : ''
  const [syncedKey, setSyncedKey] = useState(watchKey)
  if (watchKey !== syncedKey) {
    setSyncedKey(watchKey)
    if (!edited && watch) {
      setInterval(watch.interval)
      setCondition(watch.condition)
      setThreshold(String(watch.threshold))
    }
  }
  const [submitted, setSubmitted] = useState(false)
  const thresholdBad =
    condition !== 'changes' &&
    (threshold.trim() === '' || !Number.isFinite(Number(threshold)))
  const save = useWatchQuery(databaseName)
  const stop = useUnwatchQuery(databaseName)
  const Icon = watch?.state === 'firing' ? BellRingGlassIcon : BellGlassIcon

  return (
    <div className="contents">
      <Button
        type="button"
        size="icon-sm"
        variant="ghost"
        aria-expanded={open}
        title={t('viewer.console.watch.toggle')}
        aria-label={t('viewer.console.watch.toggle')}
        onClick={() => {
          setOpen((v) => !v)
        }}
      >
        <Icon className="size-5" aria-hidden="true" />
      </Button>
      {open ? (
        <form
          className="basis-full space-y-2 px-2 pb-2"
          onSubmit={(e) => {
            e.preventDefault()
            setSubmitted(true)
            if (thresholdBad) return
            save.mutate(
              {
                id: savedQueryId,
                interval,
                condition,
                threshold: Number(threshold) || 0,
              },
              {
                onSuccess: () => {
                  setEdited(false)
                  toast.add({
                    title: t('viewer.console.watch.saved'),
                    type: 'success',
                  })
                },
                onError: (err) => {
                  toast.add({ title: err.message, type: 'error' })
                },
              },
            )
          }}
        >
          <div className="flex flex-wrap items-center gap-2">
            <label className="text-xs text-muted-foreground">
              {t('viewer.console.watch.every')}
              <Input
                className="mt-1 w-20"
                value={interval}
                onChange={(e) => {
                  setEdited(true)
                  setInterval(e.target.value)
                }}
              />
            </label>
            <label className="text-xs text-muted-foreground">
              {t('viewer.console.watch.when')}
              <NativeSelect
                className="mt-1 block"
                value={condition}
                onChange={(e) => {
                  setEdited(true)
                  setCondition(e.target.value as QueryWatchCondition)
                }}
              >
                {CONDITIONS.map((c) => (
                  <option key={c} value={c}>
                    {t(`viewer.console.watch.condition.${c}`)}
                  </option>
                ))}
              </NativeSelect>
            </label>
            {condition === 'changes' ? null : (
              <label className="text-xs text-muted-foreground">
                {t('viewer.console.watch.threshold')}
                <Input
                  type="number"
                  step="any"
                  className="mt-1 w-24"
                  value={threshold}
                  aria-invalid={submitted && thresholdBad}
                  onChange={(e) => {
                    setEdited(true)
                    setThreshold(e.target.value)
                  }}
                />
              </label>
            )}
          </div>
          {submitted && thresholdBad ? (
            <p role="alert" className="text-xs text-destructive">
              {t('viewer.console.watch.thresholdError')}
            </p>
          ) : null}
          <div className="flex items-center gap-2">
            <Button type="submit" size="sm" disabled={save.isPending}>
              {t('viewer.console.watch.save')}
            </Button>
            {watch ? (
              <Button
                type="button"
                size="sm"
                variant="ghost"
                disabled={stop.isPending}
                onClick={() => {
                  stop.mutate(savedQueryId)
                }}
              >
                {t('viewer.console.watch.stop')}
              </Button>
            ) : null}
          </div>
        </form>
      ) : null}
      {watch ? (
        <p className="basis-full px-2 pb-1 text-xs text-muted-foreground">
          {watch.state === 'error'
            ? t('viewer.console.watch.status.error', {
                reason: watch.last_error ?? '',
              })
            : t(`viewer.console.watch.status.${watch.state}`, {
                value: watch.last_value ?? '-',
              })}
        </p>
      ) : null}
    </div>
  )
}

// ref: f669119dfd73
