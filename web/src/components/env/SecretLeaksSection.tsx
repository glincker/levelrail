import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { useCanWriteSensitive } from '../../hooks/useCanWriteSensitive'
import { formatDate } from '../../lib/format'
import { useDismissSecretLeak, useSecretLeaks } from '../../queries/secretLeaks'

// Hidden while there is nothing to report, so a clean app gets no extra card.
export function SecretLeaksSection({ appName }: { appName: string }) {
  const { t } = useTranslation('secretLeaks')
  const { data } = useSecretLeaks(appName)
  const dismiss = useDismissSecretLeak(appName)
  const canWrite = useCanWriteSensitive()
  if (!Array.isArray(data) || data.length === 0) return null
  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('title')}</CardTitle>
        <CardDescription>{t('description')}</CardDescription>
      </CardHeader>
      <CardContent>
        <ul className="divide-y divide-border">
          {data.map((leak) => (
            <li
              key={leak.id}
              className="flex flex-wrap items-center justify-between gap-3 py-2"
            >
              <div className="min-w-0 space-y-0.5">
                <p className="flex flex-wrap items-center gap-2 text-sm font-medium">
                  <span className="break-all font-mono">{leak.name}</span>
                  <Badge variant="muted">{t(`kind.${leak.kind}`)}</Badge>
                </p>
                <p className="text-xs text-muted-foreground">
                  {t('seen', {
                    count: leak.count,
                    when: formatDate(leak.last_seen, ''),
                  })}
                </p>
                <p className="text-xs text-muted-foreground">
                  {t(`fix.${leak.kind}`)}
                </p>
              </div>
              {canWrite ? (
                <Button
                  size="sm"
                  variant="outline"
                  disabled={dismiss.isPending}
                  onClick={() => {
                    dismiss.mutate(leak.id)
                  }}
                >
                  {t('dismiss')}
                </Button>
              ) : null}
            </li>
          ))}
        </ul>
      </CardContent>
    </Card>
  )
}

// ref: 1fce1f4ed2e6
