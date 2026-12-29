import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { safeReturnPath } from '../../lib/connectionState'

// Says why a sign-in is asked for. The code is only shown, never acted on.
export function ReturnContextNotice({ search }: { search: string }) {
  const { t } = useTranslation('attention', { useSuspense: false })
  const back = safeReturnPath(new URLSearchParams(search).get('redirect'))
  if (!back) return null
  const [path = '', query = ''] = back.split('?')
  let message: string
  if (path === '/settings/cli-access') {
    const code = new URLSearchParams(query).get('user_code') ?? ''
    message = /^[A-Za-z0-9-]{4,16}$/.test(code)
      ? t('cliApproval.returnCliCode', { code: code.toUpperCase() })
      : t('cliApproval.returnCli')
  } else if (path === '/agent-sign-in') {
    message = t('cliApproval.returnAgent')
  } else if (path === '/approve-sign-in') {
    message = t('cliApproval.returnApprove')
  } else {
    return null
  }
  return (
    <Alert role="status">
      <AlertDescription>{message}</AlertDescription>
    </Alert>
  )
}

// ref: ff5633ec412e
