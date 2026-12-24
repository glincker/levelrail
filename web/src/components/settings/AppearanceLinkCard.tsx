import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { ArrowRightGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardAction,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'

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

/** AppearanceLinkCard points at the Appearance page, where theme, density and width live. */
export function AppearanceLinkCard() {
  const { t } = useTranslation('settings')
  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('generalPage.appearanceLink.title')}</CardTitle>
        <CardDescription>
          {t('generalPage.appearanceLink.description')}
        </CardDescription>
        <CardAction>
          <AppearanceLinkButton />
        </CardAction>
      </CardHeader>
    </Card>
  )
}
