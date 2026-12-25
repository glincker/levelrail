import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { ArrowRightGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'

export function AppearanceLinkButton() {
  const { t } = useTranslation('settings')
  return (
    <Button
      size="sm"
      variant="outline"
      nativeButton={false}
      render={<Link to="/settings/appearance" />}
    >
      {t('generalPage.appearanceLink.open')}
      <ArrowRightGlassIcon size="1.4em" aria-hidden="true" />
    </Button>
  )
}
