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
import { formatSize } from '../lib/format'
import { formatRelativeTime } from '../lib/relativeTime'
import {
  useCleanupOrphanedVolumes,
  useOrphanedVolumes,
} from '../queries/orphanedVolumes'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { ListFilterInput } from './ListFilterInput'
import { useListFilter } from './useListFilter'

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
  const { t: ts } = useTranslation('settingsSections')
  const { t: tc } = useTranslation('containerManager')
  const {
    data: volumes,
    isLoading,
    isError,
    isFetching,
    refetch,
  } = useOrphanedVolumes()
  const [selected, setSelected] = useState<Set<string>>(new Set())
  const [confirmOpen, setConfirmOpen] = useState(false)
  const cleanup = useCleanupOrphanedVolumes()
  const list = useListFilter(volumes ?? [], (v) => v.name)

  if (isLoading) {
    return null
  }
  if (isError) {
    return (
      <div className="flex flex-wrap items-center gap-3 px-4 py-3">
        <p role="alert" className="text-sm text-destructive">
          {t('general.sections.volumes.loadError', { ns: 'settingsSections' })}
        </p>
        <Button
          type="button"
          variant="outline"
          size="sm"
          disabled={isFetching}
          onClick={() => void refetch()}
        >
          {ts('general.sections.volumes.retry')}
        </Button>
      </div>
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

  const sizeOf = (bytes?: number) =>
    bytes === undefined ? tc('orphan.sizeUnknown') : formatSize(bytes)

  function handleConfirmOpenChange(next: boolean) {
    setConfirmOpen(next)
    if (!next) {
      cleanup.reset()
    }
  }

  return (
    <div className="space-y-3 px-4 py-3">
      {list.filterable ? (
        <ListFilterInput
          value={list.query}
          onChange={list.setQuery}
          matched={list.shown.length}
        />
      ) : null}
      <div className="max-h-96 space-y-1 divide-y divide-border overflow-y-auto">
        {list.shown.map((v) => (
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
              {[
                sizeOf(v.size_bytes),
                v.created_at &&
                  tc('orphan.created', {
                    when: formatRelativeTime(v.created_at),
                  }),
              ]
                .filter(Boolean)
                .join(' · ')}
            </span>
          </Label>
        ))}
      </div>
      <div className="flex flex-wrap items-center justify-between gap-3">
        <p className="text-xs text-muted-foreground">
          {selectedNames.length > 0
            ? ts('general.sections.volumes.selected', {
                count: selectedNames.length,
              })
            : ts('general.sections.volumes.found', { count: volumes.length })}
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
              {ts('general.sections.volumes.cleanup')}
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
                {ts('general.sections.volumes.confirmTitle', {
                  count: selectedNames.length,
                })}
              </DialogTitle>
              <DialogDescription
                render={<div className="space-y-2 text-left" />}
              >
                <p>{ts('general.sections.volumes.confirmIntro')}</p>
                <ul className="max-h-40 list-disc space-y-1 overflow-y-auto pl-5 font-mono text-xs">
                  {selectedNames.map((name) => (
                    <li key={name}>
                      {name} (
                      {sizeOf(volumes.find((v) => v.name === name)?.size_bytes)}
                      )
                    </li>
                  ))}
                </ul>
                <p>{tc('orphan.noBackupInfo')}</p>
                <p>{ts('general.sections.volumes.confirmNote')}</p>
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
                {ts('general.sections.volumes.cancel')}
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
                          title: ts('general.sections.volumes.issues', {
                            count: result.errors.length,
                            removed: result.removed.length,
                          }),
                          description: result.errors.join('\n'),
                          type: 'error',
                        })
                        return
                      }
                      const removed = ts('general.sections.volumes.removed', {
                        count: result.removed.length,
                        size: formatSize(result.reclaimed_bytes),
                      })
                      const skipped = result.skipped?.length
                        ? ts('general.sections.volumes.skipped', {
                            count: result.skipped.length,
                          })
                        : ''
                      toast.add({
                        title: [removed, skipped].filter(Boolean).join(' '),
                        type: 'success',
                      })
                    },
                  })
                }}
              >
                {cleanup.isPending
                  ? ts('general.sections.volumes.deleting')
                  : ts('general.sections.volumes.delete')}
              </Button>
            </ModalFooter>
          </div>
        </ModalShell>
      </div>
    </div>
  )
}
