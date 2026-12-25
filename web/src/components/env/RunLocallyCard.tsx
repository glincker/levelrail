import { useTranslation } from 'react-i18next'
import { useBoundEnv } from '../../queries/envProtection'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { CodeBlock } from '@/components/ui/code-block'

/** RunLocallyCard gives the one command that runs a local process with this app's variables and databases. */
export function RunLocallyCard({ appName }: { appName: string }) {
  const { t } = useTranslation('envEditor')
  const bound = useBoundEnv(appName)
  const hasDatabase = (bound.data ?? []).some((b) => b.source === 'database')
  const flags = hasDatabase ? ' --with-databases' : ''

  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('runLocally.title')}</CardTitle>
        <CardDescription>
          {hasDatabase
            ? t('runLocally.withDatabases')
            : t('runLocally.description')}
        </CardDescription>
      </CardHeader>
      <CardContent className="space-y-2">
        <CodeBlock
          label={t('runLocally.title')}
          code={`levelrail-cli env run ${appName}${flags} -- npm run dev`}
        />
        <p className="text-xs text-muted-foreground">
          {t('runLocally.secrets')}
        </p>
      </CardContent>
    </Card>
  )
}
