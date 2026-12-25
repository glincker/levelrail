import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '../../ui/button'
import { ConfirmDialog } from '../../ui/confirm-dialog'
import { toast } from '../../ui/toast'
import {
  useStopSession,
  type DatabaseSession,
  type SessionStop,
} from '../../../queries/databaseSessions'
import { sessionOwner } from './sessionText'

export function SessionActions({
  databaseName,
  session,
  mayAct,
}: {
  databaseName: string
  session: DatabaseSession
  mayAct: boolean
}) {
  const { t } = useTranslation('dbActivity')
  const stop = useStopSession(databaseName)
  // The session shown in the dialog is the one acted on, even if the list refreshes under it.
  const [pending, setPending] = useState<SessionStop | null>(null)
  if (!mayAct || !session.can_act) return null

  const open = (action: SessionStop['action']) => {
    stop.reset()
    setPending({ action, session })
  }
  const confirm = () => {
    if (!pending) return
    stop.mutate(pending, {
      onSuccess: (res) => {
        if (res.same_app_blocking) {
          toast.add({
            type: 'warning',
            title: t('blockingAgain', { app: sessionOwner(pending.session) }),
          })
        }
        setPending(null)
      },
    })
  }

  return (
    <div className="flex shrink-0 gap-1">
      {session.state === 'active' && session.statement_id ? (
        <Button
          type="button"
          size="xs"
          variant="outline"
          onClick={() => {
            open('cancel')
          }}
        >
          {t('cancel')}
        </Button>
      ) : null}
      <Button
        type="button"
        size="xs"
        variant="destructive"
        onClick={() => {
          open('end')
        }}
      >
        {t('end')}
      </Button>
      {pending ? (
        <ConfirmDialog
          open
          onOpenChange={(next) => {
            if (!next) setPending(null)
          }}
          tone="destructive"
          title={t(`confirm.${pending.action}.title`, {
            pid: pending.session.pid,
          })}
          description={t(`confirm.${pending.action}.body`, {
            app: sessionOwner(pending.session),
          })}
          confirmLabel={t(pending.action)}
          pending={stop.isPending}
          error={stop.error?.message}
          onConfirm={confirm}
        >
          {pending.session.statement ? (
            <p className="max-h-32 overflow-auto font-mono text-xs break-all">
              {pending.session.statement}
            </p>
          ) : null}
        </ConfirmDialog>
      ) : null}
    </div>
  )
}

// ref: 0257f424844d
