import { useTranslation } from 'react-i18next'

// Opens in a new tab so a half filled form or dialog is not lost.
export function NoChannelsLink() {
  const { t } = useTranslation('common')
  return (
    <a
      href="/settings/notification-channels"
      target="_blank"
      rel="noreferrer"
      className="underline"
    >
      {t('addChannel')}
    </a>
  )
}

// ref: 8e862008e2d3
