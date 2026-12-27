import { useTranslation } from 'react-i18next'
import {
  useStatusPageSettings,
  useStatusSubscribers,
} from '../queries/statusPage'

// Mirrors notifyStatusSubscribers: mail only when an incident opens or newly resolves.
export function StatusNotifyNote({
  maintenance,
  mails,
}: Readonly<{ maintenance: boolean; mails: boolean }>) {
  const { t } = useTranslation('statusPage')
  const settings = useStatusPageSettings()
  const subs = useStatusSubscribers()
  if (settings.isPending || subs.isPending) return null

  let text: string
  if (settings.isError || subs.isError) text = t('notify.unknown')
  else if (!settings.data.enabled) text = t('notify.pageOff')
  else if (maintenance) text = t('notify.maintenance')
  else if (!mails) text = t('notify.updateOnly')
  else if (!subs.data.enabled || !subs.data.mail_ready)
    text = t('notify.noMail')
  else if (!subs.data.confirmed) text = t('notify.none')
  else text = t('notify.send', { n: subs.data.confirmed })

  return <p className="w-full text-xs text-muted-foreground">{text}</p>
}

// ref: b3ed3df46c69
