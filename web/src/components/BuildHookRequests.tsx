import { useTranslation } from 'react-i18next'
import { PlayGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import { formatDateTime } from '@/lib/formatDate'
import {
  useBuildHookRequests,
  useRunBuildHookRequest,
} from '../queries/buildHooks'

/** BuildHookRequests lists a hook's recent calls; an accepted one can run again. */
export function BuildHookRequests({
  appName,
  hookId,
}: {
  appName: string
  hookId: string
}) {
  const { t } = useTranslation('deploys')
  const requests = useBuildHookRequests(appName, hookId)
  const run = useRunBuildHookRequest(appName, hookId)

  if (requests.isError) {
    return (
      <p className="w-full text-xs text-tone-warning" role="alert">
        {t('buildHooks.history.loadError')}
      </p>
    )
  }
  if (!requests.data) return null

  return (
    <div className="w-full space-y-1">
      <p className="text-xs font-medium text-foreground">
        {t('buildHooks.history.title')}
      </p>
      {requests.data.length === 0 ? (
        <p className="text-xs text-muted-foreground">
          {t('buildHooks.history.empty')}
        </p>
      ) : (
        <ul className="max-h-64 divide-y divide-border overflow-y-auto">
          {requests.data.map((req) => (
            <li
              key={req.id}
              className="flex flex-wrap items-center justify-between gap-2 py-1"
            >
              <p className="min-w-0 break-words text-xs text-muted-foreground">
                {[
                  formatDateTime(new Date(req.received_at)),
                  t(`buildHooks.history.${req.outcome}`),
                  req.ref,
                  req.sha?.slice(0, 7),
                  req.reason || req.result,
                ]
                  .filter(Boolean)
                  .join(' · ')}
              </p>
              {req.outcome === 'accepted' ? (
                <Button
                  type="button"
                  size="xs"
                  variant="outline"
                  disabled={run.isPending}
                  onClick={() =>
                    run.mutate(req.id, {
                      onSuccess: () => {
                        toast.add({
                          title: t('buildHooks.history.running'),
                          type: 'success',
                        })
                      },
                      onError: (error) => {
                        toast.add({
                          title: t('buildHooks.toast.errorTitle'),
                          description: error.message,
                          type: 'error',
                        })
                      },
                    })
                  }
                >
                  <PlayGlassIcon className="size-4" />
                  {t('buildHooks.history.runAgain')}
                </Button>
              ) : null}
            </li>
          ))}
        </ul>
      )}
    </div>
  )
}
