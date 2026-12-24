import { useState } from 'react'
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
import { formatBytes } from '../lib/modelPreflight'
import { usePruneModelCache } from '../queries/modelPreflight'
import type { CachePruneResult } from '../types/modelPreflight'
import { TruncatedText } from '@/components/ui/TruncatedText'

// Two steps: opening the dialog runs a dry run and lists exactly what would
// go, and the confirm button removes only those volumes. The server rechecks
// every one and keeps any that a model or container has started using since.
export function PruneModelCacheDialog({
  reclaimableBytes,
  unusedDays,
}: {
  reclaimableBytes: number
  unusedDays: number
}) {
  const [open, setOpen] = useState(false)
  const preview = usePruneModelCache()
  const prune = usePruneModelCache()
  const [outcome, setOutcome] = useState<CachePruneResult | null>(null)
  const candidates = preview.data?.candidates ?? []

  function handleOpenChange(next: boolean) {
    setOpen(next)
    if (next) {
      preview.mutate({ dryRun: true })
    } else {
      preview.reset()
      prune.reset()
      setOutcome(null)
    }
  }

  function confirm() {
    prune.mutate(
      { dryRun: false, volumes: candidates.map((c) => c.volume) },
      {
        onSuccess: (result) => {
          toast.add({
            title: `Removed ${result.removed.length} cached model volume${result.removed.length === 1 ? '' : 's'}.`,
            description: `Reclaimed ${formatBytes(result.reclaimed_bytes)}.`,
            type: 'success',
          })
          if (result.skipped.length > 0) {
            setOutcome(result)
          } else {
            handleOpenChange(false)
          }
        },
      },
    )
  }

  const failure = preview.isError
    ? preview.error.message
    : prune.isError
      ? prune.error.message
      : null

  return (
    <ModalShell
      open={open}
      onOpenChange={handleOpenChange}
      size="sm"
      trigger={
        <DialogTrigger
          render={
            <Button
              size="sm"
              variant="outline"
              disabled={reclaimableBytes <= 0}
            />
          }
        >
          <BroomGlassIcon size="1.4em" aria-hidden="true" />
          Prune unused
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
            Prune unused model weights?
          </DialogTitle>
          <DialogDescription>
            Removes cached weights that no model uses and that were unused for
            over {unusedDays} days. Weights of any deployed model, or mounted by
            a running container, are never removed. Removed weights download
            again if you deploy that model later.
          </DialogDescription>
        </ModalHeader>
        {outcome ? (
          <div role="status" className="space-y-1.5 text-sm">
            <p>
              Removed {outcome.removed.length} volume
              {outcome.removed.length === 1 ? '' : 's'}; kept{' '}
              {outcome.skipped.length}.
            </p>
            <ul
              aria-label="Volumes that were not removed"
              className="max-h-48 space-y-1 overflow-auto rounded-md border border-border p-2 text-xs"
            >
              {outcome.skipped.map((k) => (
                <li key={k.volume} className="space-y-0.5">
                  <TruncatedText
                    as="span"
                    text={k.volume}
                    className="block truncate font-mono"
                  />
                  <span className="text-muted-foreground">{k.reason}</span>
                </li>
              ))}
            </ul>
          </div>
        ) : null}
        {preview.isPending ? (
          <p role="status" className="text-sm text-muted-foreground">
            Checking what would be removed...
          </p>
        ) : null}
        {!outcome && preview.isSuccess && candidates.length === 0 ? (
          <p role="status" className="text-sm text-muted-foreground">
            Nothing to prune right now.
          </p>
        ) : null}
        {!outcome && candidates.length > 0 ? (
          <ul
            aria-label="Volumes that would be removed"
            className="max-h-48 space-y-1 overflow-auto rounded-md border border-border p-2 text-xs"
          >
            {candidates.map((c) => (
              <li key={c.volume} className="flex justify-between gap-3">
                <TruncatedText
                  as="span"
                  text={c.volume}
                  className="truncate font-mono"
                />
                <span className="text-muted-foreground">
                  {c.size_bytes === null
                    ? 'size unknown'
                    : formatBytes(c.size_bytes)}
                </span>
              </li>
            ))}
          </ul>
        ) : null}
        {failure ? (
          <p role="alert" className="text-sm text-destructive">
            {failure}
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
            {outcome ? 'Close' : 'Cancel'}
          </Button>
          <Button
            type="button"
            variant="destructive"
            disabled={
              outcome !== null || candidates.length === 0 || prune.isPending
            }
            onClick={confirm}
          >
            {prune.isPending
              ? 'Removing...'
              : `Remove ${candidates.length} volume${candidates.length === 1 ? '' : 's'}`}
          </Button>
        </ModalFooter>
      </div>
    </ModalShell>
  )
}
