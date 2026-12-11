import { useTranslation } from 'react-i18next'
import { PlugGlassIcon } from '@thesvg/ui-react'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { DatabaseLinkChips } from '../databases/DatabaseLinkChips'

/** LinkedAppsCard answers "who connects": the apps linked to this database and the env var each one gets. */
export function LinkedAppsCard({ databaseName }: { databaseName: string }) {
  const { t } = useTranslation('dbNav')
  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-1.5 text-sm">
          <PlugGlassIcon className="size-5" aria-hidden="true" />
          {t('networking.linkedTitle')}
        </CardTitle>
      </CardHeader>
      <CardContent>
        <DatabaseLinkChips database={databaseName} />
      </CardContent>
    </Card>
  )
}
