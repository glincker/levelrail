import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { CircleAlertGlassIcon, ImagesGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { copyText } from '@/lib/clipboard'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { EmptyState } from '@/components/ui/empty-state'
import { ListSkeleton } from '@/components/ui/list-skeleton'
import {
  ResponsiveTable,
  type ResponsiveColumn,
} from '@/components/ui/responsive-table'
import { toast } from '@/components/ui/toast'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { useIsRoot } from '@/hooks/useIsRoot'
import { formatBytes, formatDate } from '@/lib/format'
import {
  useImageInventory,
  useRemoveImage,
  type ImageEntry,
} from '@/queries/imageInventory'
import { ClipReveal } from '@/components/ui/ClipReveal'

function imageLabel(image: ImageEntry, untagged: string): string {
  return image.tags.length > 0 ? image.tags.join(', ') : untagged
}

export function ImageRemoveDialog({
  image,
  onClose,
}: {
  image: ImageEntry | null
  onClose: () => void
}) {
  const t = useUntypedNamespaceT('containerManager')
  const { t: td } = useTranslation('diskGaps')
  const remove = useRemoveImage('')
  const label = image ? imageLabel(image, t('images.untagged')) : ''
  // Layers shared with other images stay on disk.
  const frees = image ? image.size_bytes - Math.max(image.shared_bytes, 0) : 0

  function close() {
    remove.reset()
    onClose()
  }

  return (
    <ConfirmDialog
      open={image !== null}
      onOpenChange={(open) => {
        if (!open) close()
      }}
      title={t('images.removeTitle', { name: label })}
      description={
        frees > 0
          ? `${t('images.removeBody')} ${td('imageFrees', { size: formatBytes(frees) })}`
          : t('images.removeBody')
      }
      confirmLabel={t('images.remove')}
      pendingLabel={t('images.removing')}
      tone="destructive"
      pending={remove.isPending}
      error={remove.isError ? remove.error.message : null}
      onConfirm={() => {
        if (!image) return
        remove.mutate(image.id, {
          onSuccess: () => {
            toast.add({
              title: t('images.removed', { name: label }),
              type: 'success',
            })
            close()
          },
        })
      }}
    />
  )
}

export function ImagesPanel() {
  const t = useUntypedNamespaceT('containerManager')
  const isRoot = useIsRoot()
  const { data, isLoading, isError, error, refetch } = useImageInventory('')
  const [filter, setFilter] = useState('')
  const [removing, setRemoving] = useState<ImageEntry | null>(null)

  const columns: ResponsiveColumn<ImageEntry>[] = [
    {
      id: 'tags',
      header: t('images.tags'),
      primary: true,
      cell: (i) => {
        const label = imageLabel(i, t('images.untagged'))
        return (
          <span className="block truncate font-mono font-medium">
            <ClipReveal text={label} />
            {label}
          </span>
        )
      },
    },
    {
      id: 'size',
      header: t('images.size'),
      width: 'w-24',
      cell: (i) => formatBytes(i.size_bytes),
    },
    {
      id: 'in_use',
      header: t('images.inUse'),
      width: 'w-28',
      cell: (i) => (
        <Badge variant={i.in_use ? 'success' : 'muted'}>
          {i.in_use ? t('images.inUseYes') : t('images.inUseNo')}
        </Badge>
      ),
    },
    {
      id: 'created',
      header: t('images.created'),
      priority: 2,
      cell: (i) => (
        <span className="text-muted-foreground">
          {formatDate(i.created_at, '-')}
        </span>
      ),
    },
  ]

  if (isLoading) return <ListSkeleton rows={4} />
  if (isError) {
    return (
      <Alert variant="destructive">
        <CircleAlertGlassIcon className="text-tone-danger" size="1.4em" />
        <AlertDescription className="flex flex-wrap items-center gap-3">
          {error.message}
          <Button
            size="sm"
            variant="outline"
            onClick={() => {
              void refetch()
            }}
          >
            {t('images.retry')}
          </Button>
        </AlertDescription>
      </Alert>
    )
  }
  const images = data?.images ?? []
  if (images.length === 0) {
    return (
      <EmptyState
        icon={<ImagesGlassIcon className="size-6" />}
        className="gap-2 border-0 bg-transparent py-4"
        title={t('images.emptyTitle')}
        description={t('images.emptyDescription')}
      />
    )
  }
  const needle = filter.trim().toLowerCase()
  const shown = images.filter((i) =>
    imageLabel(i, t('images.untagged')).toLowerCase().includes(needle),
  )
  return (
    <>
      <Input
        type="search"
        value={filter}
        className="mb-2 max-w-sm"
        aria-label={t('images.filter')}
        placeholder={t('images.filter')}
        onChange={(e) => {
          setFilter(e.target.value)
        }}
      />
      {shown.length === 0 ? (
        <p role="status" className="py-2 text-sm text-muted-foreground">
          {t('images.noMatch')}
        </p>
      ) : null}
      <ResponsiveTable
        rows={shown}
        columns={columns}
        getRowId={(i) => i.id}
        ariaLabel={t('images.title')}
        actions={(i) => [
          ...(i.tags[0]
            ? [
                {
                  id: 'copy',
                  label: t('images.copy'),
                  onSelect: () => {
                    void copyText(i.tags[0] ?? '').then((ok) => {
                      toast.add(
                        ok
                          ? { title: t('images.copied'), type: 'success' }
                          : { title: t('images.copyFailed'), type: 'error' },
                      )
                    })
                  },
                },
              ]
            : []),
          ...(isRoot
            ? [
                {
                  id: 'remove',
                  label: t('images.remove'),
                  tone: 'danger' as const,
                  disabled: !i.removable,
                  onSelect: () => setRemoving(i),
                },
              ]
            : []),
        ]}
        actionsLabel={(i) =>
          t('images.actionsFor', { name: imageLabel(i, t('images.untagged')) })
        }
      />
      <ImageRemoveDialog image={removing} onClose={() => setRemoving(null)} />
    </>
  )
}

// ref: 9713b3a4b8b3
