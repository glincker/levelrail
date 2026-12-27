import { useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { toast } from '@/components/ui/toast'
import { routeErrorMessage } from '@/lib/apiError'
import { announcementKeys } from '@/queries/announcements'
import { useSetRuntimeSetting } from '@/queries/runtimeSettings'

/** Saves one announcement setting and reports the result in a toast. */
export function useSaveAnnouncementSetting() {
  const { t } = useTranslation('announcements')
  const queryClient = useQueryClient()
  const mutation = useSetRuntimeSetting()
  function save(key: string, value: string | boolean, done?: () => void) {
    mutation.mutate(
      { key, value },
      {
        onSuccess: () => {
          // The feed reports the mode it runs in, so the list follows the choice.
          void queryClient.invalidateQueries({ queryKey: announcementKeys.all })
          toast.add({ title: t('card.saved'), type: 'success' })
          done?.()
        },
        onError: (e) =>
          toast.add({
            title: t('card.saveFailed', { message: routeErrorMessage(e) }),
            type: 'error',
          }),
      },
    )
  }
  return { save, pending: mutation.isPending }
}

// ref: 5fe5e1b4bc76
