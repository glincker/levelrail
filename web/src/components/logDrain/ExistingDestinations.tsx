import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import {
  useDataExportDestinations,
  useUpdateDataExportDestination,
} from '../../queries/dataExport'

/** Platform log destinations that already ship this app's logs, or can; hidden when not listable. */
export function ExistingDestinations({ appName }: { appName: string }) {
  const { t } = useTranslation('integrations')
  const { data, isError } = useDataExportDestinations()
  const update = useUpdateDataExportDestination()
  if (isError || !Array.isArray(data)) return null
  const logs = data.filter((d) => d.enabled && d.kind.startsWith('logs_'))
  if (logs.length === 0) return null
  return (
    <ul className="space-y-2 rounded-lg border border-input p-3 text-sm">
      {logs.map((d) => {
        // An empty app list means every app (internal/dataexport/logs.go).
        const sending = d.apps.length === 0 || d.apps.includes(appName)
        return (
          <li key={d.id} className="flex items-center justify-between gap-3">
            <span className="min-w-0 break-words text-foreground">
              {t(sending ? 'logDrain.sentTo' : 'logDrain.notSentTo', {
                name: d.name,
              })}
            </span>
            {sending ? null : (
              <Button
                type="button"
                size="sm"
                variant="outline"
                disabled={update.isPending}
                onClick={() => {
                  update.mutate(
                    { id: d.id, body: { apps: [...d.apps, appName] } },
                    {
                      onError: (error) => {
                        toast.add({ title: error.message, type: 'error' })
                      },
                    },
                  )
                }}
              >
                {t('logDrain.sendThere')}
              </Button>
            )}
          </li>
        )
      })}
    </ul>
  )
}

// ref: 958c793e02a9
