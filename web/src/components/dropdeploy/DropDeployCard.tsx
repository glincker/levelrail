import { useTranslation } from 'react-i18next'
import { UploadGlassIcon } from '@thesvg/ui-react'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { SitePublisher } from './SitePublisher'
import { ZipAppPublisher } from './ZipAppPublisher'

/** Overview card for a static app (drop and publish) or an app built from an upload (new zip, rebuild). */
export function DropDeployCard({
  appName,
  source = false,
}: {
  appName: string
  source?: boolean
}) {
  const { t } = useTranslation('newApp')
  return (
    <Card size="sm">
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <UploadGlassIcon className="size-5" aria-hidden="true" />
          {source ? t('zipApp.cardTitle') : t('drop.cardTitle')}
        </CardTitle>
      </CardHeader>
      <CardContent className="space-y-3">
        <p className="text-sm text-muted-foreground">
          {source ? t('zipApp.cardDescription') : t('drop.cardDescription')}
        </p>
        {source ? (
          <ZipAppPublisher appName={appName} />
        ) : (
          <SitePublisher appName={appName} />
        )}
      </CardContent>
    </Card>
  )
}
