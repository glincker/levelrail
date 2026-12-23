import { useState } from 'react'
import { CircleAlertGlassIcon, ImagesGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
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
  const remove = useRemoveImage('')
  const label = image ? imageLabel(image, t('images.untagged')) : ''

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
      description={t('images.removeBody')}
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
  const { data, isLoading, isError, error } = useImageInventory('')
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
        <AlertDescription>{error.message}</AlertDescription>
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
  return (
    <>
      <ResponsiveTable
        rows={images}
        columns={columns}
        getRowId={(i) => i.id}
        ariaLabel={t('images.title')}
        actions={
          isRoot
            ? (i) => [
                {
                  id: 'remove',
                  label: t('images.remove'),
                  tone: 'danger',
                  disabled: !i.removable,
                  onSelect: () => setRemoving(i),
                },
              ]
            : undefined
        }
        actionsLabel={(i) =>
          t('images.actionsFor', { name: imageLabel(i, t('images.untagged')) })
        }
      />
      <ImageRemoveDialog image={removing} onClose={() => setRemoving(null)} />
    </>
  )
}

// ref: 9713b3a4b8b3
