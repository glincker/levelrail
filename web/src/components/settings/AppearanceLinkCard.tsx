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

/** AppearanceLinkCard points General at the Appearance page, where density and width now live. */
export function AppearanceLinkCard({
  embedded = false,
}: {
  /** Drops the card chrome and title when a settings section already supplies them. */
  embedded?: boolean
}) {
  const { t } = useTranslation('settings')
  const open = (
    <Button
      size="sm"
      variant="outline"
      render={<Link to="/settings/appearance" />}
    >
      {t('generalPage.appearanceLink.open')}
      <ArrowRightGlassIcon size="1.4em" aria-hidden="true" />
    </Button>
  )
  if (embedded) {
    return (
      <div className="flex flex-wrap items-center justify-between gap-3 px-4 py-3">
        <p className="min-w-0 flex-1 text-sm text-muted-foreground">
          {t('generalPage.appearanceLink.description')}
        </p>
        {open}
      </div>
    )
  }
  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('generalPage.appearanceLink.title')}</CardTitle>
        <CardDescription>
          {t('generalPage.appearanceLink.description')}
        </CardDescription>
        <CardAction>{open}</CardAction>
      </CardHeader>
    </Card>
  )
}
