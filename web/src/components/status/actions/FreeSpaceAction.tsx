import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { toast } from '@/components/ui/toast'
import { useIsRoot } from '@/hooks/useIsRoot'
import { formatBytes } from '@/lib/format'
import { useDiskResilience, useFreeDiskSpace } from '@/queries/diskResilience'
import { useRefreshFeed } from './useRefreshFeed'

/** Free space on the disk row, which the browser builds with no feed item. */
export function FreeSpaceAction() {
  return useIsRoot() ? <FreeSpace /> : null
}

function FreeSpace() {
  const { t } = useTranslation('resilience')
  const { t: tf } = useTranslation('diskRowFix')
  const { data } = useDiskResilience()
  const free = useFreeDiskSpace()
  const refresh = useRefreshFeed()
  const [open, setOpen] = useState(false)
  if (!data?.free_space_available) return null

  return (
    <>
      <Button
        size="sm"
        writeAction
        onClick={() => {
          setOpen(true)
        }}
      >
        {t('disk.freeAction')}
      </Button>
      <ConfirmDialog
        open={open}
        onOpenChange={(next) => {
          if (!next) free.reset()
          setOpen(next)
        }}
        title={t('disk.freeAction')}
        description={tf('confirm')}
        confirmLabel={t('disk.freeAction')}
        pendingLabel={t('disk.freeing')}
        pending={free.isPending}
        error={free.error?.message ?? null}
        onConfirm={() => {
          free.mutate(undefined, {
            onSuccess: (r) => {
              setOpen(false)
              toast.add({
                title: t('disk.toast.freed', {
                  size: formatBytes(r.reclaimed_bytes),
                }),
                type: 'success',
              })
              refresh()
            },
          })
        }}
      />
    </>
  )
}

// ref: a4bdc9463dee
