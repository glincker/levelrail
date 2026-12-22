import { useCallback } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from '@/components/ui/toast'
import { useTestNetworkShare } from '../../queries/networkShares'

// Runs the share test and reports what was actually proven. The promise form
// keeps the toast coming after the dialog that started it has closed.
export function useShareTest() {
  const { t } = useTranslation('settings')
  const { mutateAsync, isPending } = useTestNetworkShare()
  const run = useCallback(
    (id: string, name: string) => {
      mutateAsync(id).then(
        ({ mounted }) => {
          toast.add({
            title: t(
              mounted
                ? 'networkSharesPage.test.mounted'
                : 'networkSharesPage.test.reachable',
              { name },
            ),
            type: 'success',
          })
        },
        (error: Error) => {
          toast.add({
            title: t('networkSharesPage.test.failed', { name }),
            description: error.message,
            type: 'error',
          })
        },
      )
    },
    [mutateAsync, t],
  )
  return { run, isPending }
}
