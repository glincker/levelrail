import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { ListSkeleton } from '@/components/ui/list-skeleton'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { RoleGate } from '@/components/ui/RoleGate'
import {
  useInterruptedWork,
  useRefreshAfterRun,
  useResolveInterrupted,
  type InterruptedAction,
  type InterruptedItem,
} from '../../queries/interruptedWork'
import { whatHappened } from './interruptedText'

type Choice = { item: string; action: InterruptedAction }

/** Shows what can be done about the cut off work of one app, then follows the choice. */
export default function InterruptedWorkDialog({
  app,
  onClose,
}: {
  app: string
  onClose: () => void
}) {
  const { t } = useTranslation('interruptedWork')
  const group = useId()
  const stoppedId = useId()
  const work = useInterruptedWork(app)
  const resolve = useResolveInterrupted(app)
  const refresh = useRefreshAfterRun(app)
  const [choice, setChoice] = useState<Choice | null>(null)
  const [leaveStopped, setLeaveStopped] = useState(false)

  const started = resolve.data?.run
  // Only this dialog's own run counts, never the record of an earlier one.
  const run =
    started && work.data?.run?.id === started.id ? work.data.run : started
  const items = work.data?.items ?? []
  const item = items.find((i) => i.id === choice?.item)
  const way = item?.actions?.find((a) => a.action === choice?.action)
  const failure = resolve.error ?? work.error

  const close = () => {
    if (run) refresh()
    onClose()
  }

  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open && !resolve.isPending) close()
      }}
      size="md"
      title={t('dialog.title')}
      subtitle={app}
      focusBody
    >
      <div className="grid gap-4 text-sm">
        {run ? (
          <RunStatus state={run.state} message={run.message} />
        ) : (
          <>
            {work.isPending ? <ListSkeleton rows={2} /> : null}
            {work.data?.busy ? <p role="status">{t('dialog.busy')}</p> : null}
            {work.data && !work.data.busy && items.length === 0 ? (
              <p role="status">{t('dialog.nothing')}</p>
            ) : null}
            {items.map((i) => (
              <ItemChoice
                key={i.id}
                item={i}
                group={group}
                chosen={choice?.item === i.id ? choice.action : undefined}
                disabled={resolve.isPending}
                onChoose={(action) => {
                  resolve.reset()
                  setLeaveStopped(false)
                  setChoice({ item: i.id, action })
                }}
              />
            ))}
            {way && way.action !== 'finish' ? (
              <label htmlFor={stoppedId} className="flex items-center gap-2">
                <Checkbox
                  id={stoppedId}
                  checked={leaveStopped}
                  disabled={resolve.isPending}
                  onCheckedChange={(next) => setLeaveStopped(next === true)}
                />
                {t('dialog.leaveStopped')}
              </label>
            ) : null}
            {failure ? (
              <Alert variant="destructive">
                <AlertDescription>
                  <p>{failure.message}</p>
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    onClick={() => {
                      resolve.reset()
                      setChoice(null)
                      void work.refetch()
                    }}
                  >
                    {t('dialog.readAgain')}
                  </Button>
                </AlertDescription>
              </Alert>
            ) : null}
          </>
        )}
        <ModalFooter>
          <Button
            type="button"
            variant="outline"
            disabled={resolve.isPending}
            onClick={close}
          >
            {t('dialog.close')}
          </Button>
          {!run ? (
            <RoleGate ability="root">
              <Button
                type="button"
                writeAction
                disabled={!item || !way || resolve.isPending || resolve.isError}
                onClick={() => {
                  if (item && way) {
                    resolve.mutate({ item, action: way.action, leaveStopped })
                  }
                }}
              >
                {t('dialog.confirm')}
              </Button>
            </RoleGate>
          ) : null}
        </ModalFooter>
      </div>
    </ModalShell>
  )
}

function ItemChoice({
  item,
  group,
  chosen,
  disabled,
  onChoose,
}: {
  item: InterruptedItem
  group: string
  chosen?: InterruptedAction
  disabled: boolean
  onChoose: (action: InterruptedAction) => void
}) {
  const { t } = useTranslation('interruptedWork')
  const actions = item.actions ?? []
  return (
    <fieldset className="min-w-0 space-y-2 rounded-lg border p-3">
      <legend className="sr-only">{item.volume ?? item.app}</legend>
      <p className="break-words">{whatHappened(t, item)}</p>
      {actions.length === 0 ? (
        <p className="text-muted-foreground">{t('dialog.noAction')}</p>
      ) : null}
      {actions.map((a) => (
        <label key={a.action} className="flex items-start gap-2">
          <input
            type="radio"
            name={group}
            className="mt-1 accent-primary"
            checked={chosen === a.action}
            disabled={disabled}
            onChange={() => onChoose(a.action)}
          />
          <span className="min-w-0 break-words">
            {a.action === 'finish' && !item.to_node
              ? a.text
              : t(`action.${a.action}`, {
                  app: item.app,
                  volume: item.volume ?? '',
                  to: item.to_node ?? '',
                })}
            {a.risk ? (
              <span className="block text-xs text-destructive">
                {t('dialog.risk')}
              </span>
            ) : null}
          </span>
        </label>
      ))}
    </fieldset>
  )
}

function RunStatus({
  state,
  message,
}: {
  state: 'running' | 'done' | 'failed'
  message?: string
}) {
  const { t } = useTranslation('interruptedWork')
  if (state === 'running') {
    return (
      <p role="status" className="font-medium">
        {t('run.running')}
      </p>
    )
  }
  return (
    <Alert variant={state === 'done' ? 'default' : 'destructive'}>
      <AlertDescription>
        <p className="font-medium">{t(`run.${state}`)}</p>
        {message ? <p className="break-words text-xs">{message}</p> : null}
      </AlertDescription>
    </Alert>
  )
}

// ref: 2265a9cd8a01
