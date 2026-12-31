import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { BroomGlassIcon, TriangleAlertGlassIcon } from '@thesvg/ui-react'
import {
  DialogDescription,
  DialogTitle,
  DialogTrigger,
} from '@/components/ui/dialog'
import {
  ModalFooter,
  ModalHeader,
  ModalShell,
} from '@/components/ui/modal-shell'
import { Button } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import { formatBytes } from '../lib/format'
import {
  useSystemPrunePlan,
  useTriggerSystemPrune,
} from '../queries/systemPrune'

function PlanGroup({
  title,
  names,
  none,
}: {
  title: string
  names: string[]
  none: string
}) {
  return (
    <div>
      <p className="font-medium">
        {title} ({names.length})
      </p>
      {names.length === 0 ? (
        <p className="text-muted-foreground">{none}</p>
      ) : (
        <ul className="list-disc pl-5 font-mono text-xs break-all">
          {names.map((name) => (
            <li key={name}>{name}</li>
          ))}
        </ul>
      )}
    </div>
  )
}

// POST /api/v1/system/prune's frontend trigger, the General settings
// page's "Clean up now" action. Unlike RestartAppButton (a single app,
// non-destructive: the reconciler proves the new container healthy
// before removing the old one), this deletes real Docker resources
// fleet-wide with no undo, the same "destructive, needs a confirm
// dialog, not a bare button" reasoning DeleteAppDialog's own header
// comment gives for app deletion. The dialog body states plainly what
// this does and doesn't touch, mirroring internal/docker/prune.go's own
// safety design so an operator isn't guessing: only genuinely unused
// resources go, nothing this control plane still considers desired.
export function CleanUpDockerDialog() {
  const [open, setOpen] = useState(false)
  const triggerPrune = useTriggerSystemPrune()
  const plan = useSystemPrunePlan(open)
  const { t } = useTranslation('cleanUpDocker')

  function handleOpenChange(next: boolean) {
    setOpen(next)
    if (!next) {
      triggerPrune.reset()
    }
  }

  return (
    <ModalShell
      open={open}
      onOpenChange={handleOpenChange}
      size="sm"
      trigger={
        <DialogTrigger render={<Button variant="outline" size="sm" />}>
          <BroomGlassIcon className="size-5" aria-hidden="true" />
          {t('dialog.trigger')}
        </DialogTrigger>
      }
      focusBody
    >
      <div className="grid gap-4">
        <ModalHeader>
          <DialogTitle className="flex items-center gap-1.5">
            <TriangleAlertGlassIcon
              className="size-6 text-tone-warning"
              aria-hidden="true"
            />
            {t('dialog.title')}
          </DialogTitle>
          <DialogDescription render={<div className="space-y-2 text-left" />}>
            <p>{t('dialog.removes')}</p>
            <ul className="list-disc space-y-1 pl-5">
              <li>{t('dialog.stopped')}</li>
              <li>{t('dialog.dangling')}</li>
              <li>{t('dialog.anonymous')}</li>
              <li>{t('dialog.buildkit')}</li>
            </ul>
            <p>{t('dialog.never')}</p>
          </DialogDescription>
        </ModalHeader>
        {plan.isPending ? (
          <p className="text-sm text-muted-foreground">{t('loading')}</p>
        ) : plan.isError ? (
          <p role="alert" className="text-sm text-destructive">
            {t('failed', { error: plan.error.message })}
          </p>
        ) : (
          <div className="max-h-64 space-y-2 overflow-y-auto text-sm">
            <PlanGroup
              title={t('containers')}
              names={plan.data.containers_removed}
              none={t('none')}
            />
            <PlanGroup
              title={t('images')}
              names={plan.data.images_removed}
              none={t('none')}
            />
            <PlanGroup
              title={t('volumes')}
              names={plan.data.volumes_removed}
              none={t('none')}
            />
            <p>
              {t('buildCache', {
                size: formatBytes(plan.data.build_cache_reclaimed_bytes),
              })}
            </p>
          </div>
        )}
        {triggerPrune.isError ? (
          <p role="alert" className="text-sm text-destructive">
            {triggerPrune.error.message}
          </p>
        ) : null}
        <ModalFooter>
          <Button
            type="button"
            variant="outline"
            onClick={() => {
              handleOpenChange(false)
            }}
          >
            {t('dialog.cancel')}
          </Button>
          <Button
            type="button"
            disabled={triggerPrune.isPending || !plan.isSuccess}
            onClick={() => {
              triggerPrune.mutate(undefined, {
                onSuccess: (result) => {
                  setOpen(false)
                  const reclaimed =
                    result.containers_reclaimed_bytes +
                    result.images_reclaimed_bytes +
                    result.volumes_reclaimed_bytes +
                    result.build_cache_reclaimed_bytes
                  if (result.errors && result.errors.length > 0) {
                    toast.add({
                      title: t('dialog.issues', {
                        total: result.errors.length,
                        size: formatBytes(reclaimed),
                      }),
                      description: result.errors.join('; '),
                      type: 'error',
                    })
                    return
                  }
                  toast.add({
                    title:
                      reclaimed > 0
                        ? t('dialog.done', { size: formatBytes(reclaimed) })
                        : t('dialog.nothing'),
                    type: 'success',
                  })
                },
              })
            }}
          >
            {triggerPrune.isPending
              ? t('dialog.cleaning')
              : t('dialog.trigger')}
          </Button>
        </ModalFooter>
      </div>
    </ModalShell>
  )
}
