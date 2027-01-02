import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  useChartNotes,
  useCreateChartNote,
  useDeleteChartNote,
} from '../queries/chartNotes'
import type { ResolvedTimeRange } from '../lib/timeRange'
import { formatDateTime } from '@/lib/formatDate'
import { Button } from './ui/button'
import { Input } from './ui/input'
import { useUndoable } from './ui/toast'

// Adds notes to an app's charts and lists the ones inside the shown range.
export function ChartNotesPanel({
  appName,
  range,
  selectedAt,
  onAdded,
}: {
  appName: string
  range: ResolvedTimeRange
  /** The selected chart time; a new note marks it instead of now. */
  selectedAt?: number
  onAdded?: () => void
}) {
  const { t } = useTranslation('observability')
  const [text, setText] = useState('')
  const { data, error } = useChartNotes(appName)
  const create = useCreateChartNote(appName)
  const remove = useDeleteChartNote(appName)
  const { t: tc } = useTranslation('common')
  const undoable = useUndoable()
  const [hidden, setHidden] = useState<string[]>([])
  const unhide = (id: string) => setHidden((h) => h.filter((x) => x !== id))
  const removeLater = (id: string) => {
    setHidden((h) => [...h, id])
    undoable({
      title: t('chartNotes.deleted'),
      undoLabel: tc('undo.action'),
      onCommit: () => remove.mutate(id, { onSettled: () => unhide(id) }),
      onUndo: () => unhide(id),
    })
  }
  const shown = (data?.notes ?? []).filter((n) => {
    if (hidden.includes(n.id)) return false
    const at = Date.parse(n.at)
    return at >= range.from.getTime() && at <= range.to.getTime()
  })
  const failure = create.error ?? remove.error ?? error

  return (
    <div className="mt-4 space-y-2 rounded-lg border border-border bg-card p-4">
      <form
        className="flex flex-wrap items-center gap-2"
        onSubmit={(e) => {
          e.preventDefault()
          if (!text.trim()) return
          create.mutate(
            {
              text,
              at:
                selectedAt === undefined
                  ? undefined
                  : new Date(selectedAt).toISOString(),
            },
            {
              onSuccess: () => {
                setText('')
                onAdded?.()
              },
            },
          )
        }}
      >
        <Input
          className="min-w-0 flex-1"
          aria-label={t('chartNotes.label')}
          placeholder={t('chartNotes.placeholder')}
          maxLength={data?.max_chars}
          value={text}
          onChange={(e) => {
            setText(e.target.value)
          }}
        />
        <Button
          type="submit"
          size="sm"
          variant="outline"
          disabled={!text.trim() || create.isPending}
        >
          {selectedAt === undefined
            ? t('chartNotes.addNow')
            : t('chartNotes.addSelected')}
        </Button>
      </form>
      {failure ? (
        <p role="alert" className="text-sm text-destructive">
          {failure.message}
        </p>
      ) : null}
      {shown.length > 0 ? (
        <ul className="space-y-1">
          {shown.map((n) => (
            <li
              key={n.id}
              className="flex flex-wrap items-center justify-between gap-2 text-sm"
            >
              <span className="min-w-0 break-words text-foreground">
                {n.text}
                <span className="ml-2 text-xs text-muted-foreground">
                  {t('chartNotes.byline', {
                    author: n.author,
                    time: formatDateTime(new Date(n.at)),
                  })}
                </span>
              </span>
              <Button
                type="button"
                size="sm"
                variant="ghost"
                aria-label={t('chartNotes.deleteNote', { text: n.text })}
                onClick={() => {
                  removeLater(n.id)
                }}
              >
                {t('chartNotes.delete')}
              </Button>
            </li>
          ))}
        </ul>
      ) : null}
    </div>
  )
}

// ref: cd8af2c476da
