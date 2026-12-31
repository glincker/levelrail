import { useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { toast, toastAction } from '@/components/ui/toast'
import {
  fetchRecentlyDeleted,
  recentlyDeletedKeys,
  useRestoreRecentlyDeleted,
  type RecentlyDeletedKind,
} from '../../queries/recentlyDeleted'

// Offers undo only when the server really kept a restorable copy of what was deleted.
export function useUndoDeleteToast() {
  const { t } = useTranslation(['lifecycle', 'common'])
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  // mutateAsync still settles after the delete dialog has unmounted.
  const { mutateAsync } = useRestoreRecentlyDeleted()

  return async (kind: RecentlyDeletedKind, name: string) => {
    const rows = await queryClient
      .fetchQuery({
        queryKey: recentlyDeletedKeys.all,
        queryFn: ({ signal }) => fetchRecentlyDeleted(signal),
        staleTime: 0,
      })
      .catch(() => [])
    if (
      !Array.isArray(rows) ||
      !rows.some((e) => e.kind === kind && e.name === name)
    )
      return
    const id = toast.add({
      title: t('recentlyDeleted.canRestore', { name }),
      timeout: 0,
      actionProps: toastAction(t('recentlyDeleted.undo'), () => {
        toast.close(id)
        mutateAsync({ kind, name }).then(
          ({ pending }) => {
            toast.add(
              pending
                ? {
                    title: t('recentlyDeleted.restoreHeld', { name }),
                    type: 'info',
                    actionProps: toastAction(t('common:held.link'), () => {
                      void navigate({ to: '/approvals' })
                    }),
                  }
                : {
                    title: t('recentlyDeleted.restored', { name }),
                    type: 'success',
                  },
            )
          },
          (err: Error) => {
            toast.add({
              title: t('recentlyDeleted.restoreFailed', {
                name,
                message: err.message,
              }),
              type: 'error',
            })
          },
        )
      }),
    })
  }
}

// ref: 3ee64dd8b89b
