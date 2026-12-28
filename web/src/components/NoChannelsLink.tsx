import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'

// Opens in a new tab so a half filled form or dialog is not lost.
export function NoChannelsLink() {
  const { t } = useTranslation('common')
  return (
    <Link
      to="/settings/notification-channels"
      target="_blank"
      className="underline"
    >
      {t('addChannel')}
    </Link>
  )
}

// ref: 8e862008e2d3
