import { useNavigate } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { toast, toastAction } from '@/components/ui/toast'

// Destroying leaves DNS records behind, pointing at an address the provider can hand out again.
export function useDestroyedNotice() {
  const { t } = useTranslation(['nodes', 'nodeRetire'])
  const navigate = useNavigate()
  return () => {
    toast.add({
      title: t('nodeRetire:destroy.dnsNote'),
      type: 'warning',
      actionProps: toastAction(t('nodeRetire:destroy.reviewDns'), () => {
        void navigate({ to: '/dns' })
      }),
    })
  }
}

// ref: 99f9f03bc754
