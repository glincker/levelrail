import { MailGlassIcon } from '@thesvg/ui-react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import type { PreviewEnvironment } from '../types/previewEnvironment'

/** Opens the preview's captured mail. The server sends the path only to a caller who may read it. */
export function PreviewMailLink({ preview }: { preview: PreviewEnvironment }) {
  const { t } = useTranslation('previews')
  if (!preview.mail_url) return null
  return (
    <Button
      size="sm"
      variant="ghost"
      nativeButton={false}
      render={<Link to={preview.mail_url} />}
    >
      <MailGlassIcon size="1.4em" aria-hidden="true" />
      {t('row.openMail')}
    </Button>
  )
}

// ref: 7220e8962b81
