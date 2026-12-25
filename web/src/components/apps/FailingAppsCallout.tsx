import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { failingAppsQueryOptions } from '../../queries/appPages'
import { FailureReason } from './AppFailure'

/** Names the first failing app with its fix link, and offers to filter to all of them. */
export default function FailingAppsCallout({
  count,
  onShow,
}: Readonly<{ count: number; onShow: () => void }>) {
  const { t } = useTranslation('appRows')
  const { data } = useQuery(failingAppsQueryOptions())
  const first = data?.[0]
  return (
    <Alert variant="destructive">
      <TriangleAlertGlassIcon aria-hidden="true" />
      <AlertDescription className="flex flex-wrap items-center justify-between gap-x-4 gap-y-2">
        <span className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1">
          <span className="font-medium text-foreground">
            {t('callout.title', { count })}
          </span>
          {first ? (
            <>
              <span className="font-medium">{first.name}</span>
              <FailureReason status={first.status} name={first.name} />
            </>
          ) : null}
        </span>
        <Button size="sm" variant="outline" onClick={onShow}>
          {t('callout.show')}
        </Button>
      </AlertDescription>
    </Alert>
  )
}

// ref: 6c1f6514c15e
