import { useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useVirtualizer } from '@tanstack/react-virtual'
import {
  DownloadGlassIcon,
  LinkGlassIcon,
  TrashGlassIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { toast } from '@/components/ui/toast'
import { formatBytes } from '@/lib/modelPreflight'
import {
  bucketDownloadUrl,
  useDeleteBucketObject,
  useDeleteBucketObjects,
} from '../../queries/storageBuckets'
import type { BucketObject } from '../../types/storageBuckets'
import { formatDate } from '@/lib/formatDate'
import { ClipReveal } from '@/components/ui/ClipReveal'
import { BucketShareDialog } from './BucketShareDialog'

const GRID =
  'grid grid-cols-[1rem_minmax(0,1fr)_5.5rem_9rem_7rem] items-center gap-3 px-3'
const ROW_HEIGHT = 40

interface Props {
  bucketId: string
  objects: BucketObject[]
  hasMore: boolean
  loadingMore: boolean
  onLoadMore: () => void
}

/** BucketFileList is the virtualized file table of one bucket. */
export function BucketFileList({
  bucketId,
  objects,
  hasMore,
  loadingMore,
  onLoadMore,
}: Readonly<Props>) {
  const { t } = useTranslation('storageBuckets')
  const parentRef = useRef<HTMLDivElement>(null)
  const [toDelete, setToDelete] = useState<string | null>(null)
  const remove = useDeleteBucketObject()
  const removeMany = useDeleteBucketObjects()
  const [sharing, setSharing] = useState<string | null>(null)
  const [selected, setSelected] = useState<ReadonlySet<string>>(new Set())
  const [confirmMany, setConfirmMany] = useState(false)
  // Only listed files count, so a filter change never deletes unseen ones.
  const chosen = objects.map((o) => o.key).filter((k) => selected.has(k))
  const allChosen = objects.length > 0 && chosen.length === objects.length
  const virtualizer = useVirtualizer({
    count: objects.length,
    getScrollElement: () => parentRef.current,
    estimateSize: () => ROW_HEIGHT,
    overscan: 8,
  })

  function toggle(key: string, on: boolean) {
    setSelected((prev) => {
      const next = new Set(prev)
      if (on) next.add(key)
      else next.delete(key)
      return next
    })
  }

  function confirmDeleteMany() {
    removeMany.mutate(
      { id: bucketId, keys: chosen },
      {
        onSuccess: (failed) => {
          setConfirmMany(false)
          setSelected(new Set(failed))
          toast.add(
            failed.length === 0
              ? {
                  title: t('browser.deletedMany', { count: chosen.length }),
                  type: 'success',
                }
              : {
                  title: t('browser.deleteSomeFailed', {
                    failed: failed.length,
                    count: chosen.length,
                  }),
                  type: 'error',
                },
          )
        },
      },
    )
  }

  function confirmDelete() {
    if (!toDelete) return
    remove.mutate(
      { id: bucketId, key: toDelete },
      {
        onSuccess: () => {
          setToDelete(null)
          toast.add({ title: t('browser.deleted'), type: 'success' })
        },
        onError: (error) =>
          toast.add({
            title: t('browser.deleteFailed'),
            description: error.message,
            type: 'error',
          }),
      },
    )
  }

  return (
    <div className="space-y-2">
      {chosen.length > 0 ? (
        <div className="flex justify-end">
          <Button
            type="button"
            variant="destructive"
            size="sm"
            onClick={() => setConfirmMany(true)}
          >
            {t('browser.deleteSelected', { count: chosen.length })}
          </Button>
        </div>
      ) : null}
      <div className="rounded-lg border border-border bg-card">
        <div
          className={`${GRID} border-b border-border py-2 text-xs font-medium text-muted-foreground`}
        >
          <Checkbox
            aria-label={t('browser.selectAll')}
            checked={allChosen}
            indeterminate={chosen.length > 0 && !allChosen}
            onCheckedChange={(on) =>
              setSelected(new Set(on ? objects.map((o) => o.key) : []))
            }
          />
          <span>{t('browser.colName')}</span>
          <span>{t('browser.colSize')}</span>
          <span>{t('browser.colModified')}</span>
          <span className="text-right">{t('browser.colActions')}</span>
        </div>
        <div ref={parentRef} className="h-72 overflow-auto">
          <div
            className="relative w-full"
            style={{ height: virtualizer.getTotalSize() }}
          >
            {virtualizer.getVirtualItems().map((v) => {
              const o = objects[v.index]
              if (!o) return null
              return (
                <div
                  key={v.key}
                  className={`${GRID} absolute top-0 left-0 w-full border-b border-border/50 text-sm`}
                  style={{
                    height: v.size,
                    transform: `translateY(${v.start}px)`,
                  }}
                >
                  <Checkbox
                    aria-label={t('browser.selectFile', { key: o.key })}
                    checked={selected.has(o.key)}
                    onCheckedChange={(on) => toggle(o.key, on)}
                  />
                  <span className="truncate font-mono text-xs">
                    <ClipReveal text={o.key} />
                    {o.key}
                  </span>
                  <span className="text-muted-foreground tabular-nums">
                    {formatBytes(o.size)}
                  </span>
                  <span className="text-muted-foreground">
                    {formatDate(new Date(o.last_modified))}
                  </span>
                  <span className="flex justify-end gap-1">
                    <Button
                      render={
                        <a
                          href={bucketDownloadUrl(bucketId, o.key)}
                          download
                          aria-label={t('browser.download')}
                        />
                      }
                      nativeButton={false}
                      variant="ghost"
                      size="icon-xs"
                    >
                      <DownloadGlassIcon size="1.4em" aria-hidden="true" />
                    </Button>
                    <Button
                      type="button"
                      variant="ghost"
                      size="icon-xs"
                      aria-label={t('browser.copyLink')}
                      onClick={() => setSharing(o.key)}
                    >
                      <LinkGlassIcon size="1.4em" aria-hidden="true" />
                    </Button>
                    <Button
                      type="button"
                      variant="ghost"
                      size="icon-xs"
                      aria-label={t('browser.delete')}
                      onClick={() => setToDelete(o.key)}
                    >
                      <TrashGlassIcon size="1.4em" aria-hidden="true" />
                    </Button>
                  </span>
                </div>
              )
            })}
          </div>
        </div>
      </div>
      {hasMore ? (
        <div className="flex justify-center">
          <Button
            type="button"
            variant="outline"
            size="sm"
            disabled={loadingMore}
            onClick={onLoadMore}
          >
            {t('browser.loadMore')}
          </Button>
        </div>
      ) : null}
      <ConfirmDialog
        open={toDelete !== null}
        onOpenChange={(open) => {
          if (!open) setToDelete(null)
        }}
        title={t('browser.deleteTitle')}
        description={t('browser.deleteDescription', { key: toDelete ?? '' })}
        confirmLabel={t('browser.delete')}
        tone="destructive"
        pending={remove.isPending}
        onConfirm={confirmDelete}
      />
      <ConfirmDialog
        open={confirmMany}
        onOpenChange={setConfirmMany}
        title={t('browser.deleteSelectedTitle', { count: chosen.length })}
        description={t('browser.deleteSelectedDescription')}
        confirmLabel={t('browser.delete')}
        tone="destructive"
        pending={removeMany.isPending}
        onConfirm={confirmDeleteMany}
      />
      {sharing !== null ? (
        <BucketShareDialog
          bucketId={bucketId}
          method="GET"
          initialKey={sharing}
          onClose={() => setSharing(null)}
        />
      ) : null}
    </div>
  )
}
