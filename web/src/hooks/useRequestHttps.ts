import { useTranslation } from 'react-i18next'
import { toast } from '@/components/ui/toast'
import { requestCertificate } from '../queries/domainCert'

// Requests a real certificate for a new app's domain. The form may be closed by
// then, so the outcome is reported with a toast.
export function useRequestHttps(): (domain: string) => void {
  const { t } = useTranslation('https')
  return (domain: string) => {
    const host = domain.trim().toLowerCase()
    if (!host) return
    void requestCertificate(host, { staging: false }).then(
      () => {
        toast.add({
          title: t('createCert.requested', { domain: host }),
          type: 'success',
        })
      },
      (error: Error) => {
        toast.add({
          title: t('createCert.failed', { domain: host }),
          description: error.message,
          type: 'error',
        })
      },
    )
  }
}
