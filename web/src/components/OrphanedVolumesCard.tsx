import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { TrashGlassIcon, TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Label } from '@/components/ui/label'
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
import { toast } from '@/components/ui/toast'
import { formatBytes } from '../lib/format'
import {
  useCleanupOrphanedVolumes,
  useOrphanedVolumes,
} from '../queries/orphanedVolumes'
import { TruncatedText } from '@/components/ui/TruncatedText'

// OrphanedVolumesCard is the System Prune page's companion for a gap
// POST /system/prune deliberately never closes: a named Docker volume
// (an app's storage attachment, a database's data volume) whose owning
// app/database/storage attachment was deleted is never touched by that
// endpoint (internal/docker/prune.go's PruneAnonymousVolumes only ever
// removes Docker's own anonymous volumes, on purpose, so a real
// database volume is never at risk from an operator clicking "clean up
// now"). This card is the detection-first surface for that other,
// equally real leak: list what's actually orphaned, let the operator
// pick which ones, confirm, then delete exactly those.
export function OrphanedVolumesCard() {
  const { t } = useTranslation()
  const { data: volumes, isLoading, isError } = useOrphanedVolumes()
  const [selected, setSelected] = useState<Set<string>>(new Set())
  const [confirmOpen, setConfirmOpen] = useState(false)
  const cleanup = useCleanupOrphanedVolumes()

  if (isLoading) {
    return null
  }
  if (isError) {
    return (
      <p role="alert" className="px-4 py-3 text-sm text-destructive">
        {t('general.sections.volumes.loadError', { ns: 'settingsSections' })}
      </p>
    )
  }
  if (!volumes || volumes.length === 0) {
    return (
      <p className="px-4 py-3 text-sm text-muted-foreground">
        {t('general.sections.volumes.none', { ns: 'settingsSections' })}
      </p>
    )
  }

  function toggle(name: string) {
    setSelected((prev) => {
      const next = new Set(prev)
      if (next.has(name)) {
        next.delete(name)
      } else {
        next.add(name)
      }
      return next
    })
  }

  const selectedNames = [...selected].filter((name) =>
    volumes.some((v) => v.name === name),
  )

  function handleConfirmOpenChange(next: boolean) {
    setConfirmOpen(next)
    if (!next) {
      cleanup.reset()
    }
  }

  return (
    <div className="space-y-3 px-4 py-3">
      <div className="space-y-1 divide-y divide-border">
        {volumes.map((v) => (
          <Label
            key={v.name}
            className="flex cursor-pointer items-center justify-between gap-3 py-2 font-normal"
          >
            <span className="flex items-center gap-2 min-w-0">
              <Checkbox
                checked={selected.has(v.name)}
                onCheckedChange={() => {
                  toggle(v.name)
                }}
              />
              <TruncatedText
                as="span"
                text={v.name}
                className="truncate font-mono text-sm text-foreground"
              />
            </span>
            <span className="shrink-0 text-xs text-muted-foreground">
              {formatBytes(v.size_bytes)}
            </span>
          </Label>
        ))}
      </div>
      <div className="flex flex-wrap items-center justify-between gap-3">
        <p className="text-xs text-muted-foreground">
          {selectedNames.length > 0
            ? `${selectedNames.length} selected`
            : `${volumes.length} orphaned volume(s) found`}
        </p>
        <ModalShell
          open={confirmOpen}
          onOpenChange={handleConfirmOpenChange}
          size="sm"
          trigger={
            <DialogTrigger
              render={
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  disabled={selectedNames.length === 0}
                />
              }
            >
              <TrashGlassIcon className="size-5" aria-hidden="true" />
              Clean up selected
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
                Delete {selectedNames.length} volume
                {selectedNames.length === 1 ? '' : 's'}?
              </DialogTitle>
              <DialogDescription
                render={<div className="space-y-2 text-left" />}
              >
                <p>This permanently deletes:</p>
                <ul className="max-h-40 list-disc space-y-1 overflow-y-auto pl-5 font-mono text-xs">
                  {selectedNames.map((name) => (
                    <li key={name}>{name}</li>
                  ))}
                </ul>
                <p>
                  Each one is re-checked right before deletion; if an app or
                  database started referencing it again in the meantime, it is
                  skipped instead. This cannot be undone.
                </p>
              </DialogDescription>
            </ModalHeader>
            {cleanup.isError ? (
              <p className="text-sm text-destructive">
                {cleanup.error.message}
              </p>
            ) : null}
            <ModalFooter>
              <Button
                type="button"
                variant="outline"
                onClick={() => {
                  handleConfirmOpenChange(false)
                }}
              >
                Cancel
              </Button>
              <Button
                type="button"
                disabled={cleanup.isPending}
                onClick={() => {
                  cleanup.mutate(selectedNames, {
                    onSuccess: (result) => {
                      setConfirmOpen(false)
                      setSelected(new Set())
                      if (result.errors && result.errors.length > 0) {
                        toast.add({
                          title: `Clean up finished with ${result.errors.length} issue(s). Removed ${result.removed.length}.`,
                          description: result.errors.join('\n'),
                          type: 'error',
                        })
                        return
                      }
                      const skippedNote =
                        result.skipped && result.skipped.length > 0
                          ? ` (${result.skipped.length} no longer orphaned, skipped)`
                          : ''
                      toast.add({
                        title: `Removed ${result.removed.length} volume(s), reclaimed ${formatBytes(result.reclaimed_bytes)}${skippedNote}.`,
                        type: 'success',
                      })
                    },
                  })
                }}
              >
                {cleanup.isPending ? 'Deleting...' : 'Delete'}
              </Button>
            </ModalFooter>
          </div>
        </ModalShell>
      </div>
    </div>
  )
}
