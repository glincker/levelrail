import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { BroomGlassIcon } from '@thesvg/ui-react'
import { DialogDescription, DialogTitle } from '@/components/ui/dialog'
import {
  ModalFooter,
  ModalHeader,
  ModalShell,
} from '@/components/ui/modal-shell'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Badge } from '@/components/ui/badge'
import { toast } from '@/components/ui/toast'
import { formatBytes } from '../../lib/format'
import { useCleanupPreview, useRunCleanup } from '../../queries/nodeCapacity'
import type { CleanupClass } from '../../types/nodeCapacity'
import { CLASS_HINT, CLASS_TITLE } from './capacityKeys'

function ClassRow({ cls }: Readonly<{ cls: CleanupClass }>) {
  const { t } = useTranslation(['nodes', 'nodeCapacity'])
  return (
    <li className="space-y-1 rounded-lg border p-3">
      <div className="flex items-center justify-between gap-2">
        <span className="text-sm font-medium">{t(CLASS_TITLE[cls.name])}</span>
        <span className="flex items-center gap-2 text-sm">
          {cls.deletable ? null : (
            <Badge variant="muted">{t('nodeCapacity:neverRemoved')}</Badge>
          )}
          {formatBytes(cls.bytes)}
        </span>
      </div>
      <p className="text-xs text-muted-foreground">{t(CLASS_HINT[cls.name])}</p>
      {cls.items.length > 0 ? (
        <p className="truncate text-xs text-muted-foreground">
          {cls.items
            .slice(0, 5)
            .map((i) => i.name)
            .join(', ')}
          {cls.items.length > 5
            ? ` ${t('nodeCapacity:more', { count: cls.items.length - 5 })}`
            : ''}
        </p>
      ) : null}
    </li>
  )
}

export function FreeSpaceDialog({ nodeId }: Readonly<{ nodeId: string }>) {
  const { t } = useTranslation(['nodes', 'nodeCapacity'])
  const [open, setOpen] = useState(false)
  const preview = useCleanupPreview(nodeId)
  const run = useRunCleanup(nodeId)
  const classes = preview.data?.preview.classes ?? []
  const total = preview.data?.preview.total_bytes ?? 0

  function handleOpenChange(next: boolean) {
    setOpen(next)
    if (next) {
      preview.mutate()
    } else {
      preview.reset()
      run.reset()
    }
  }

  return (
    <>
      <Button variant="outline" onClick={() => handleOpenChange(true)}>
        <BroomGlassIcon className="size-5" />
        {t('nodeCapacity:freeSpace')}
      </Button>
      <ModalShell
        open={open}
        onOpenChange={handleOpenChange}
        size="md"
        focusBody
      >
        <div className="grid gap-4">
          <ModalHeader>
            <DialogTitle>{t('nodeCapacity:dialogTitle')}</DialogTitle>
            <DialogDescription>
              {t('nodeCapacity:dialogBody')}
            </DialogDescription>
          </ModalHeader>
          {preview.isPending ? (
            <p className="text-sm text-muted-foreground">
              {t('nodeCapacity:scanning')}
            </p>
          ) : null}
          {preview.isError ? (
            <Alert variant="destructive">
              <AlertDescription>{preview.error.message}</AlertDescription>
            </Alert>
          ) : null}
          {classes.length > 0 ? (
            <ul className="space-y-2">
              {classes.map((c) => (
                <ClassRow key={c.name} cls={c} />
              ))}
            </ul>
          ) : null}
          {run.isError ? (
            <Alert variant="destructive">
              <AlertDescription>{run.error.message}</AlertDescription>
            </Alert>
          ) : null}
          {run.data?.error ? (
            <Alert variant="destructive">
              <AlertDescription>
                {t('nodeCapacity:problems.partial', {
                  size: formatBytes(run.data.freed_bytes),
                  error: run.data.error,
                })}
              </AlertDescription>
            </Alert>
          ) : null}
          <ModalFooter>
            <Button variant="ghost" onClick={() => handleOpenChange(false)}>
              {t('nodeCapacity:cancel')}
            </Button>
            <Button
              disabled={!preview.isSuccess || total <= 0 || run.isPending}
              onClick={() =>
                run.mutate(undefined, {
                  onSuccess: (res) => {
                    // A 200 can still carry a partial failure: keep it on screen.
                    if (res.error) return
                    handleOpenChange(false)
                    toast.add({
                      title: t('nodeCapacity:freed', {
                        size: formatBytes(res.freed_bytes),
                      }),
                      type: 'success',
                    })
                  },
                })
              }
            >
              {run.isPending
                ? t('nodeCapacity:freeing')
                : t('nodeCapacity:confirm', { size: formatBytes(total) })}
            </Button>
          </ModalFooter>
        </div>
      </ModalShell>
    </>
  )
}
