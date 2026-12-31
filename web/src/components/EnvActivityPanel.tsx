import { Trans, useTranslation } from 'react-i18next'
import { Link } from '@tanstack/react-router'
import { RestoreGlassIcon } from '@thesvg/ui-react'
import { useAppConfigActivity } from '../queries/auditLog'
import { ApiError } from '../lib/apiError'
import { LoadError } from './LoadError'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { Badge } from '@/components/ui/badge'
import { ListSkeleton } from '@/components/ui/list-skeleton'
import { formatDateTime } from '@/lib/formatDate'

function formatDate(iso: string): string {
  return formatDateTime(new Date(iso))
}

// Deliberately generic: the audit log records that a PUT reached this
// app's config endpoint, its actor, and its timestamp, never a
// field-level diff (internal/store/audit.go never stores request
// bodies, so it has nothing to diff and can never leak an env or secret
// value). "Configuration updated" is all this panel can honestly say.
export function EnvActivityPanel({ appName }: { appName: string }) {
  const { t } = useTranslation('envDialogs')
  const { data, isLoading, isError, error, refetch } = useAppConfigActivity(
    appName,
    5,
  )

  // A non-root actor can never read the audit log, so a 403 stays quiet on
  // top of the editor. Any other failure says so and offers a retry.
  if (isError) {
    if (error instanceof ApiError && error.status === 403) return null
    return (
      <LoadError
        title={t('activity.title')}
        error={error}
        onRetry={() => void refetch()}
      />
    )
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <RestoreGlassIcon className="size-5" />
          {t('activity.title')}
        </CardTitle>
        <CardDescription>
          <Trans
            t={t}
            i18nKey="activity.description"
            components={{
              auditLink: (
                <Link
                  to="/settings/audit-log"
                  className="underline underline-offset-2"
                />
              ),
            }}
          />
        </CardDescription>
      </CardHeader>
      <CardContent>
        {isLoading ? (
          <ListSkeleton rows={3} />
        ) : data && data.length > 0 ? (
          <ul className="space-y-2">
            {data.map((entry) => (
              <li
                key={entry.id}
                className="flex flex-wrap items-center gap-2 text-sm"
              >
                <span className="text-muted-foreground">
                  {formatDate(entry.created_at)}
                </span>
                <span className="font-medium text-foreground">
                  {entry.actor_name}
                </span>
                <Badge variant="outline">{t('activity.updated')}</Badge>
              </li>
            ))}
          </ul>
        ) : (
          <p className="text-sm text-muted-foreground">{t('activity.empty')}</p>
        )}
      </CardContent>
    </Card>
  )
}
