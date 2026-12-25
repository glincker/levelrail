import { useCallback, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ModalShell } from '@/components/ui/modal-shell'
import { useStepUpGate } from '../../hooks/useStepUpGate'
import {
  dropMail,
  mailDropScope,
  planMailDrop,
} from '../../queries/mailDelivery'
import { StepUpDialog } from '../env/StepUpDialog'

/** Shows the messages as they are now, then gives up on exactly those. */
export default function MailGiveUpDialog({
  app,
  ids,
  onClose,
}: {
  app: string
  ids: number[]
  onClose: () => void
}) {
  const { t } = useTranslation('mailDelivery')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [done, setDone] = useState<number | null>(null)
  const plan = useQuery({
    queryKey: ['mail', 'drop-plan', app, ids.join(',')],
    queryFn: () => planMailDrop(app, ids),
    gcTime: 0,
    staleTime: Infinity,
    retry: false,
  })
  const { refetch } = plan
  const onError = useCallback(
    (e: unknown) => {
      setError(e instanceof Error ? e.message : String(e))
      // The queue may have moved; what is shown must be what is given up.
      void refetch()
    },
    [refetch],
  )
  const gate = useStepUpGate(onError)
  const shown = plan.isError ? undefined : plan.data

  const giveUp = async () => {
    if (!shown) return
    setBusy(true)
    setError(null)
    await gate.guard(mailDropScope(app), async () => {
      const result = await dropMail(app, ids, shown.plan_hash)
      setDone(result.changed)
    })
    setBusy(false)
  }

  return (
    <>
      <ModalShell
        open
        onOpenChange={(next) => {
          if (!next && !busy) onClose()
        }}
        size="md"
        title={t('drop.title')}
        subtitle={t('drop.subtitle')}
        footer={
          done !== null ? (
            <Button onClick={onClose}>{t('close')}</Button>
          ) : (
            <>
              <Button variant="outline" disabled={busy} onClick={onClose}>
                {t('cancel')}
              </Button>
              <Button
                variant="destructive"
                disabled={busy || plan.isFetching || !shown}
                onClick={() => void giveUp()}
              >
                {t('giveUp', { total: shown?.count ?? 0 })}
              </Button>
            </>
          )
        }
      >
        <div className="space-y-3 text-sm">
          {error && (
            <p role="alert" className="text-tone-danger">
              {error}
            </p>
          )}
          {done !== null ? (
            <p role="status">{t('drop.done', { total: done })}</p>
          ) : plan.isError ? (
            <p role="alert" className="text-tone-danger">
              {plan.error.message}
            </p>
          ) : !shown ? (
            <p className="text-muted-foreground">{t('reading')}</p>
          ) : (
            <>
              <p>{t('drop.warning', { total: shown.count })}</p>
              {shown.skipped > 0 && (
                <p className="text-muted-foreground">
                  {t('drop.skipped', { total: shown.skipped })}
                </p>
              )}
              <ul className="space-y-1 text-xs">
                {shown.messages.map((m) => (
                  <li key={m.id} className="break-all">
                    {m.id} {m.domain}: {t(`cause.${m.cause}.title`)}
                  </li>
                ))}
              </ul>
            </>
          )}
        </div>
      </ModalShell>
      <StepUpDialog
        scope={gate.pending?.scope ?? null}
        onVerified={() => {
          void gate.onVerified()
        }}
        onCancel={gate.cancel}
      />
    </>
  )
}

// ref: 9290c543e5af
