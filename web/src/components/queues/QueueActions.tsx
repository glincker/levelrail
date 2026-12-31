import { LoadError } from '@/components/LoadError'
import { lazy, Suspense, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ModalShell } from '@/components/ui/modal-shell'
import { toast } from '@/components/ui/toast'
import {
  autoscaleQueryOptions,
  useAutoscaleActions,
} from '../../queries/autoscale'
import { AutoscaleForm } from '../autoscale/AutoscaleForm'

const CreateAlertRuleDialog = lazy(() =>
  import('../CreateAlertRuleDialog').then((m) => ({
    default: m.CreateAlertRuleDialog,
  })),
)

const DEFAULT_BACKLOG = 100

function ScaleDialog({
  appName,
  queueRef,
  onClose,
}: Readonly<{ appName: string; queueRef: string; onClose: () => void }>) {
  const { t } = useTranslation('appQueues')
  const query = useQuery(autoscaleQueryOptions(appName))
  const { save } = useAutoscaleActions(appName)
  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
      size="md"
      title={t('actions.scale')}
    >
      {query.isError ? (
        <LoadError error={query.error} onRetry={() => void query.refetch()} />
      ) : query.data === undefined ? null : (
        <AutoscaleForm
          appName={appName}
          initialQueue={queueRef}
          policy={query.data}
          pending={save.isPending}
          serverError={save.error?.message ?? null}
          onCancel={onClose}
          onSave={(fields) => {
            save.mutate(fields, {
              onSuccess: () => {
                toast.add({ title: t('actions.scaleSaved'), type: 'success' })
                onClose()
              },
            })
          }}
        />
      )}
    </ModalShell>
  )
}

export function QueueActions({
  appName,
  queueRef,
  queue,
}: Readonly<{ appName: string; queueRef: string; queue: string }>) {
  const { t } = useTranslation('appQueues')
  const [open, setOpen] = useState<'scale' | 'alert' | null>(null)
  const close = () => {
    setOpen(null)
  }
  return (
    <div className="flex flex-wrap gap-2">
      <Button
        type="button"
        size="xs"
        variant="outline"
        aria-label={t('actions.scaleNamed', { queue })}
        onClick={() => {
          setOpen('scale')
        }}
      >
        {t('actions.scale')}
      </Button>
      <Button
        type="button"
        size="xs"
        variant="ghost"
        aria-label={t('actions.alertNamed', { queue })}
        onClick={() => {
          setOpen('alert')
        }}
      >
        {t('actions.alert')}
      </Button>
      {open === 'scale' ? (
        <ScaleDialog appName={appName} queueRef={queueRef} onClose={close} />
      ) : null}
      {open === 'alert' ? (
        <Suspense fallback={null}>
          <CreateAlertRuleDialog
            appName={appName}
            prefill={{
              name: `${queue}-backlog`,
              kind: 'queue_backlog',
              metric: queueRef,
              threshold: DEFAULT_BACKLOG,
              forDuration: '5m',
            }}
            onClose={close}
          />
        </Suspense>
      ) : null}
    </div>
  )
}

// ref: 17d3ad0b599a
