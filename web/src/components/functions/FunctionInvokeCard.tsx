import { useTranslation } from 'react-i18next'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { CommandBlock } from '@/components/ui/code-block'

export function FunctionInvokeCard({ url }: Readonly<{ url: string }>) {
  const { t } = useTranslation('functions')
  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('detail.overview.invokeUrl')}</CardTitle>
      </CardHeader>
      <CardContent className="space-y-3">
        <CommandBlock
          code={url}
          prompt={false}
          wrap
          label={t('detail.overview.invokeUrl')}
        />
        <p className="text-sm text-muted-foreground">
          {t('detail.overview.curl')}
        </p>
        <CommandBlock
          code={`curl -i '${url.replaceAll("'", "'\\''")}'`}
          wrap
          label={t('detail.overview.curl')}
        />
      </CardContent>
    </Card>
  )
}

// ref: 63d820a6f291
