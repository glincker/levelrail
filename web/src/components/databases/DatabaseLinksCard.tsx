import { useTranslation } from 'react-i18next'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { DatabaseAppLogins } from './DatabaseAppLogins'
import { DatabaseLinkChips } from './DatabaseLinkChips'

export function DatabaseLinksCard({ database }: { database: string }) {
  const { t } = useTranslation('databases')
  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('links.title')}</CardTitle>
      </CardHeader>
      <CardContent className="space-y-4">
        <p className="text-sm text-muted-foreground">
          {t('links.description')}
        </p>
        <DatabaseLinkChips database={database} />
        <DatabaseAppLogins database={database} />
      </CardContent>
    </Card>
  )
}
