import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { RotateCwGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { toast } from '@/components/ui/toast'
import { useRestartProject } from '../queries/projects'
import type { ProjectRestartResponse } from '../types/projectDetail'

// The apps a project action left alone, with an optional forced retry.
export function SkippedAppsDialog({
  skipped,
  title,
  description,
  forceLabel,
  pending,
  onForce,
  onClose,
}: {
  skipped: { name: string; reason: string; database?: boolean }[]
  title?: string
  description: string
  forceLabel: string
  pending: boolean
  onForce?: () => void
  onClose: () => void
}) {
  const { t } = useTranslation('resources')
  return (
    <Dialog
      open={skipped.length > 0}
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
    >
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>{title ?? t('projectRestart.skippedTitle')}</DialogTitle>
          <DialogDescription>{description}</DialogDescription>
        </DialogHeader>
        <ul className="max-h-64 space-y-2 overflow-auto text-sm">
          {skipped.map((s) => (
            <li key={`${s.database ? 'database' : 'app'}:${s.name}`}>
              <span className="font-medium">
                {s.database
                  ? t('projectRestart.skippedDatabase', { name: s.name })
                  : s.name}
              </span>
              <span className="block text-xs text-muted-foreground">
                {s.reason}
              </span>
            </li>
          ))}
        </ul>
        <DialogFooter>
          <Button variant="outline" onClick={onClose}>
            {t('dialog.close')}
          </Button>
          {onForce ? (
            <Button variant="destructive" disabled={pending} onClick={onForce}>
              {forceLabel}
            </Button>
          ) : null}
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

// Bulk restart every app filed under a project. One app failing or being
// skipped does not stop the rest, so skips are listed with their reasons.
export function RestartProjectButton({
  id,
  disabled,
}: {
  id: string
  /** True when the project has no apps to restart at all. */
  disabled?: boolean
}) {
  const { t } = useTranslation('resources')
  const restartProject = useRestartProject()
  const [skipped, setSkipped] = useState<
    NonNullable<ProjectRestartResponse['skipped']>
  >([])
  const [forced, setForced] = useState(false)

  function restart(force: boolean) {
    restartProject.mutate(
      { id, force },
      {
        onSuccess: (result) => {
          setForced(force)
          setSkipped(result.skipped ?? [])
          if (result.failed && result.failed.length > 0) {
            toast.add({
              title: t('projectRestart.failed', {
                restarted: result.restarted_count,
                names: result.failed.join(', '),
              }),
              type: 'error',
            })
            return
          }
          if (result.restarted_count > 0) {
            toast.add({
              title: t('projectRestart.started', {
                restarted: result.restarted_count,
              }),
              type: 'success',
            })
          } else if (!result.skipped?.length) {
            toast.add({ title: t('projectRestart.none'), type: 'success' })
          }
        },
        onError: (error) => {
          toast.add({ title: error.message, type: 'error' })
        },
      },
    )
  }

  return (
    <>
      <Button
        variant="outline"
        size="sm"
        disabled={disabled || restartProject.isPending}
        onClick={() => restart(false)}
      >
        <RotateCwGlassIcon className="size-5" aria-hidden="true" />
        {restartProject.isPending
          ? t('projectRestart.pending')
          : t('projectRestart.button')}
      </Button>
      <SkippedAppsDialog
        skipped={skipped}
        description={t('projectRestart.skippedDescription')}
        forceLabel={t('projectRestart.force')}
        pending={restartProject.isPending}
        onForce={forced ? undefined : () => restart(true)}
        onClose={() => setSkipped([])}
      />
    </>
  )
}
