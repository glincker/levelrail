import { useState } from 'react'
import { TrashGlassIcon, TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { Button } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import { useDeleteNotificationChannel } from '../queries/notificationChannels'
import type { NotificationChannel } from '../types/notificationChannel'

// Mirrors DeleteBackupTargetDialog. Unlike that dialog, deleting a
// channel is never blocked: attached apps have channel_id cleared instead.
export function DeleteNotificationChannelDialog({
  channel,
}: {
  channel: NotificationChannel
}) {
  const [open, setOpen] = useState(false)
  const deleteChannel = useDeleteNotificationChannel()

  function handleOpenChange(next: boolean) {
    setOpen(next)
    if (!next) {
      deleteChannel.reset()
    }
  }

  return (
    <>
      <Button
        variant="destructive"
        size="sm"
        onClick={() => {
          handleOpenChange(true)
        }}
      >
        <TrashGlassIcon className="size-5" aria-hidden="true" />
        Delete
      </Button>
      <ModalShell
        open={open}
        onOpenChange={handleOpenChange}
        size="sm"
        title={
          <span className="flex items-center gap-1.5 text-destructive">
            <TriangleAlertGlassIcon
              className="size-6 text-tone-warning"
              aria-hidden="true"
            />
            Delete &ldquo;{channel.name}&rdquo;?
          </span>
        }
        subtitle="Any app currently attached to this channel stops receiving notifications through it and keeps its other settings. This cannot be undone."
        focusBody
      >
        <div className="grid gap-4">
          {deleteChannel.isError ? (
            <p className="text-sm text-destructive">
              {deleteChannel.error.message}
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
              Cancel
            </Button>
            <Button
              type="button"
              variant="destructive"
              disabled={deleteChannel.isPending}
              onClick={() => {
                deleteChannel.mutate(channel.id, {
                  onSuccess: () => {
                    setOpen(false)
                    toast.add({
                      title: `Channel "${channel.name}" deleted.`,
                      type: 'success',
                    })
                  },
                  onError: (error) => {
                    toast.add({
                      title: `Could not delete "${channel.name}".`,
                      description: error.message,
                      type: 'error',
                    })
                  },
                })
              }}
            >
              {deleteChannel.isPending ? 'Deleting...' : 'Delete'}
            </Button>
          </ModalFooter>
        </div>
      </ModalShell>
    </>
  )
}
