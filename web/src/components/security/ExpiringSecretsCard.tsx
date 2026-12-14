import { useTranslation } from 'react-i18next'
import { Link } from '@tanstack/react-router'
import { Badge } from '@/components/ui/badge'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { formatDate } from '../../lib/format'
import { useExpiringSecrets } from '../../queries/secretExpiry'

// Root-only list of secrets that expire inside the server warning window.
export function ExpiringSecretsCard({ isRoot }: Readonly<{ isRoot: boolean }>) {
  const { t } = useTranslation('secretRotation')
  const { data, isError, error } = useExpiringSecrets(isRoot)
  if (!isRoot) return null
  const items = data?.items ?? []

  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('expiry.cardTitle')}</CardTitle>
        <CardDescription>
          {data
            ? t('expiry.cardDescription', { days: data.warn_days })
            : t('expiry.cardLoading')}
        </CardDescription>
      </CardHeader>
      <CardContent>
        {isError ? (
          <p role="alert" className="text-sm text-destructive">
            {error.message}
          </p>
        ) : items.length === 0 ? (
          <p className="text-sm text-muted-foreground">
            {t('expiry.cardEmpty')}
          </p>
        ) : (
          <ul className="divide-y divide-border rounded-lg border border-border">
            {items.map((s) => (
              <li
                key={`${s.app}/${s.key}`}
                className="flex flex-wrap items-center justify-between gap-3 px-3 py-2"
              >
                <Link
                  to="/apps/$name/environment"
                  params={{ name: s.app }}
                  className="truncate font-mono text-sm hover:underline"
                >
                  {s.app}/{s.key}
                </Link>
                <span className="flex items-center gap-2 text-xs text-muted-foreground">
                  {formatDate(s.expires_at, t('unknownDate'))}
                  <Badge variant={s.expired ? 'destructive' : 'warning'}>
                    {s.expired
                      ? t('expiry.state.expiredShort')
                      : t('expiry.daysLeft', { count: s.days_left })}
                  </Badge>
                </span>
              </li>
            ))}
          </ul>
        )}
      </CardContent>
    </Card>
  )
}

// ref: bd2cc5d1342e
