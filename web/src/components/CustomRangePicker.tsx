import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from './ui/button'
import { Input } from './ui/input'
import { toLocalInput } from '../lib/observabilityFormat'

export function CustomRangePicker({
  from,
  to,
  onApply,
}: {
  from: Date
  to: Date
  onApply: (from: Date, to: Date) => void
}) {
  const { t } = useTranslation('observability')
  const errorId = useId()
  // Let a live range tick until the first edit, then freeze both endpoints.
  const [draft, setDraft] = useState<{ start: string; end: string } | null>(
    null,
  )
  const { start, end } = draft ?? {
    start: toLocalInput(from),
    end: toLocalInput(to),
  }
  const s = new Date(start)
  const e = new Date(end)
  const invalidTime =
    !Number.isFinite(s.getTime()) ||
    !Number.isFinite(e.getTime()) ||
    toLocalInput(s) !== start ||
    toLocalInput(e) !== end
  const error = invalidTime
    ? t('range.invalidTime')
    : s >= e
      ? t('range.invalidOrder')
      : null

  return (
    <form
      className="flex flex-wrap items-center gap-2"
      onSubmit={(ev) => {
        ev.preventDefault()
        if (!error) {
          setDraft(null)
          onApply(s, e)
        }
      }}
    >
      <label className="flex min-w-0 max-w-full flex-wrap items-center gap-1 text-xs text-muted-foreground">
        {t('range.from')}
        <Input
          type="datetime-local"
          required
          aria-invalid={Boolean(error)}
          aria-describedby={error ? errorId : undefined}
          value={start}
          onChange={(ev) => {
            setDraft({ start: ev.target.value, end })
          }}
          className="h-8 w-auto max-w-full text-xs"
        />
      </label>
      <label className="flex min-w-0 max-w-full flex-wrap items-center gap-1 text-xs text-muted-foreground">
        {t('range.to')}
        <Input
          type="datetime-local"
          required
          aria-invalid={Boolean(error)}
          aria-describedby={error ? errorId : undefined}
          value={end}
          onChange={(ev) => {
            setDraft({ start, end: ev.target.value })
          }}
          className="h-8 w-auto max-w-full text-xs"
        />
      </label>
      <Button
        type="submit"
        size="sm"
        variant="outline"
        disabled={Boolean(error)}
      >
        {t('range.apply')}
      </Button>
      {error ? (
        <p
          role="status"
          id={errorId}
          className="basis-full text-xs text-destructive"
        >
          {error}
        </p>
      ) : null}
    </form>
  )
}
