import { useTranslation } from 'react-i18next'
import { useQuery } from '@tanstack/react-query'
import { deployAttemptsQueryOptions } from '../queries/deployAttempts'
import { Link } from '@tanstack/react-router'
import { Button } from '@/components/ui/button'

// A failed preview has no container, so its logs are the failed deploy's build log.
export function PreviewLogsLink({
  previewApp,
  failed = false,
}: {
  previewApp: string
  failed?: boolean
}) {
  const { t } = useTranslation('previews')
  const attempts = useQuery({
    ...deployAttemptsQueryOptions(previewApp),
    enabled: failed,
  })
  const attempt = failed
    ? attempts.data?.find((a) => a.status === 'failed')
    : undefined
  return (
    <Button
      size="sm"
      variant="ghost"
      nativeButton={false}
      render={
        attempt ? (
          <Link
            to="/apps/$name/deploys/$deployId/logs"
            params={{ name: previewApp, deployId: attempt.id }}
          />
        ) : (
          <Link to="/apps/$name/logs" params={{ name: previewApp }} />
        )
      }
    >
      {t('row.logs')}
    </Button>
  )
}
