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
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'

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
  const t = useUntypedNamespaceT('models')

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
            title: t('prune.removedToast', { count: result.removed.length }),
            description: t('prune.reclaimed', {
              size: formatBytes(result.reclaimed_bytes),
            }),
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
          {t('prune.trigger')}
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
            {t('prune.title')}
          </DialogTitle>
          <DialogDescription>
            {t('prune.description', { days: unusedDays })}
          </DialogDescription>
        </ModalHeader>
        {outcome ? (
          <div role="status" className="space-y-1.5 text-sm">
            <p>
              {t('prune.outcome', { count: outcome.removed.length })}{' '}
              {t('prune.kept', { count: outcome.skipped.length })}
            </p>
            <ul
              aria-label={t('prune.keptList')}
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
            {t('prune.checking')}
          </p>
        ) : null}
        {!outcome && preview.isSuccess && candidates.length === 0 ? (
          <p role="status" className="text-sm text-muted-foreground">
            {t('prune.nothing')}
          </p>
        ) : null}
        {!outcome && candidates.length > 0 ? (
          <ul
            aria-label={t('prune.candidates')}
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
                    ? t('cache.sizeUnknown')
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
            {outcome ? t('prune.close') : t('prune.cancel')}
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
              ? t('prune.removing')
              : t('prune.remove', { count: candidates.length })}
          </Button>
        </ModalFooter>
      </div>
    </ModalShell>
  )
}
