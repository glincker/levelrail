import { LoadError } from '@/components/LoadError'
import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ModalFooter } from '@/components/ui/modal-shell'
import {
  domainMoveQueryOptions,
  useResumeDomainMove,
  useUndoDomainMove,
} from '../../queries/domainMoves'

export function DomainMoveProgress({
  id,
  onClose,
}: {
  id: string
  onClose: () => void
}) {
  const { t } = useTranslation('domainMoveAll')
  const move = useQuery(domainMoveQueryOptions(id))
  const resume = useResumeDomainMove()
  const undo = useUndoDomainMove()
  const [confirming, setConfirming] = useState(false)
  const data = move.data
  if (move.isError && !data) {
    return <LoadError error={move.error} onRetry={() => void move.refetch()} />
  }
  if (!data) {
    return <p className="text-sm text-muted-foreground">{t('loading')}</p>
  }
  const hosts = data.hosts ?? []
  const apps = (data.apps ?? []).filter((a) => a.state !== 'unchanged')
  const resumable =
    data.status === 'interrupted' || data.status === 'needs_attention'
  const undoable =
    !data.undoing && data.status !== 'running' && data.status !== 'undone'
  const error = resume.error ?? undo.error
  const row = (
    key: string,
    name: string,
    state: string,
    reason?: string,
    detail?: string,
  ) => (
    <li key={key} className="flex flex-wrap items-baseline gap-2 text-xs">
      <span className="font-mono break-all">{name}</span>
      <span className="font-medium">{t(`state.${state}`)}</span>
      {reason ? (
        <span className="text-muted-foreground">{t(`reason.${reason}`)}</span>
      ) : null}
      {detail ? (
        <span className="w-full break-words text-muted-foreground">
          {detail}
        </span>
      ) : null}
    </li>
  )

  return (
    <div className="space-y-4">
      <p className="text-sm font-medium" role="status">
        {data.from} {'->'} {data.to}: {t(`status.${data.status}`)}
      </p>
      <ul className="space-y-1.5">
        {hosts.map((h) =>
          row(
            h.old_host,
            `${h.old_host} -> ${h.new_host}`,
            h.state,
            h.reason,
            h.detail,
          ),
        )}
        {apps.map((a) =>
          row(`app:${a.app}`, a.app, a.state, a.reason, a.detail),
        )}
      </ul>
      {data.hidden_apps > 0 ? (
        <p className="text-xs text-muted-foreground">
          {t('hidden', { count: data.hidden_apps })}
        </p>
      ) : null}
      {confirming ? (
        <div className="space-y-1 rounded-lg border border-border p-3 text-xs">
          <p className="font-medium">{t('undoPlan.title')}</p>
          <ul className="list-disc pl-4">
            {hosts
              .filter((h) => h.redirected)
              .map((h) => (
                <li key={`r-${h.old_host}`} className="break-all">
                  {t('undoPlan.redirect', {
                    old: h.old_host,
                    new: h.new_host,
                  })}
                </li>
              ))}
            {apps
              .filter((a) => a.state === 'done' || a.state === 'failed')
              .filter((a) => (a.variables ?? []).length > 0)
              .map((a) => (
                <li key={`v-${a.app}`} className="break-words">
                  {t('undoPlan.variables', {
                    app: a.app,
                    names: (a.variables ?? []).join(', '),
                  })}
                </li>
              ))}
            {hosts
              .filter((h) => h.added_by_move)
              .map((h) => (
                <li key={`h-${h.new_host}`} className="break-all">
                  {t('undoPlan.remove', { host: h.new_host, app: h.app })}
                </li>
              ))}
          </ul>
          <p className="text-muted-foreground">{t('undoPlan.dns')}</p>
        </div>
      ) : null}
      {error ? (
        <p className="text-sm text-destructive" role="alert">
          {error.message}
        </p>
      ) : null}
      <ModalFooter>
        <Button type="button" variant="ghost" onClick={onClose}>
          {t('close')}
        </Button>
        {undoable ? (
          <Button
            type="button"
            variant={confirming ? 'destructive' : 'outline'}
            disabled={undo.isPending}
            onClick={() => {
              if (!confirming) {
                setConfirming(true)
                return
              }
              undo.mutate(
                { id: data.id, as_of: data.updated_at },
                {
                  onSettled: () => {
                    setConfirming(false)
                  },
                },
              )
            }}
          >
            {confirming ? t('undoConfirm') : t('undo')}
          </Button>
        ) : null}
        {resumable ? (
          <Button
            type="button"
            disabled={resume.isPending}
            onClick={() => {
              resume.mutate(data.id)
            }}
          >
            {t(data.undoing ? 'resumeUndo' : 'resume')}
          </Button>
        ) : null}
      </ModalFooter>
    </div>
  )
}

// ref: 44accc5be842
