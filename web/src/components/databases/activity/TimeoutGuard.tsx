import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '../../ui/button'
import { Checkbox } from '../../ui/checkbox'
import { ConfirmDialog } from '../../ui/confirm-dialog'
import {
  useSetSessionTimeouts,
  type SessionTimeout,
  type TimeoutChange,
} from '../../../queries/databaseSessions'

export function TimeoutGuard({
  databaseName,
  timeouts,
  otherStaged,
}: {
  databaseName: string
  timeouts: SessionTimeout[]
  otherStaged: boolean
}) {
  const { t } = useTranslation('dbActivity')
  const apply = useSetSessionTimeouts(databaseName)
  const [shown, setShown] = useState<TimeoutChange[] | null>(null)
  const [undo, setUndo] = useState<TimeoutChange[] | null>(null)
  const [offered, setOffered] = useState<TimeoutChange[]>([])
  const changesOf = (optional: boolean) =>
    timeouts
      .filter((x) => x.current !== x.suggested && !!x.optional === optional)
      .map((x) => ({ name: x.name, old: x.current, new: x.suggested }))
  const proposed = changesOf(false)
  if (proposed.length === 0 && !undo) return null
  const value = (v: string) => v || t('timeouts.default')

  const open = (changes: TimeoutChange[], optional: TimeoutChange[]) => {
    apply.reset()
    setOffered(optional)
    setShown(changes)
  }
  const confirm = () => {
    if (!shown) return
    apply.mutate(shown, {
      onSuccess: () => {
        setUndo(shown.map((c) => ({ name: c.name, old: c.new, new: c.old })))
        setShown(null)
      },
    })
  }

  return (
    <div className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
      {otherStaged ? <p>{t('timeouts.otherStaged')}</p> : null}
      {!otherStaged && proposed.length > 0 ? (
        <Button
          type="button"
          size="xs"
          variant="outline"
          onClick={() => {
            open(proposed, changesOf(true))
          }}
        >
          {t('timeouts.set')}
        </Button>
      ) : null}
      {!otherStaged && undo ? (
        <Button
          type="button"
          size="xs"
          variant="ghost"
          onClick={() => {
            open(undo, [])
          }}
        >
          {t('timeouts.undo')}
        </Button>
      ) : null}
      {shown ? (
        <ConfirmDialog
          open
          onOpenChange={(next) => {
            if (!next) setShown(null)
          }}
          title={t('timeouts.title')}
          description={t('timeouts.restart')}
          confirmLabel={t('timeouts.apply')}
          pending={apply.isPending}
          error={apply.error?.message}
          onConfirm={confirm}
        >
          <dl className="space-y-1 text-xs">
            {shown.map((c) => (
              <div key={c.name}>
                <dt className="font-mono break-all">{c.name}</dt>
                <dd className="text-muted-foreground">
                  {t('timeouts.change', {
                    old: value(c.old),
                    next: value(c.new),
                  })}
                </dd>
              </div>
            ))}
          </dl>
          {offered.map((c) => (
            <label key={c.name} className="flex items-start gap-2 text-xs">
              <Checkbox
                checked={shown.includes(c)}
                onCheckedChange={(on) => {
                  setShown(on ? [...shown, c] : shown.filter((x) => x !== c))
                }}
              />
              <span>
                {t('timeouts.optional', { name: c.name, value: c.new })}
              </span>
            </label>
          ))}
        </ConfirmDialog>
      ) : null}
    </div>
  )
}

// ref: 5c5659ac1dbd
