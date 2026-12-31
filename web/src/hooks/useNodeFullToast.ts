import { useNavigate } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { toastAction } from '@/components/ui/toast'
import { isNodeFullError } from '../lib/nodeFull'

// Extra toast fields for an error toast: the cleanup button when the server is full.
export function useNodeFullToast() {
  const { t } = useTranslation('templates')
  const navigate = useNavigate()
  return (error: Error) =>
    isNodeFullError(error)
      ? {
          description: `${error.message} ${t('nodeFull.scope')}`,
          actionProps: toastAction(t('nodeFull.freeDisk'), () => {
            void navigate({ to: '/storage', search: { drawer: 'cleanup' } })
          }),
        }
      : {}
}

// ref: 3a4de24adb1c
