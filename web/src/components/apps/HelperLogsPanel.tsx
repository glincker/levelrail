import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { helperKey, helperLogsQueryOptions } from '../../queries/appHelpers'
import type { AppHelper } from '../../types/appHelpers'
import { Button } from '@/components/ui/button'

interface HelperLogsPanelProps {
  appName: string
  helpers: AppHelper[]
  selected?: string
  onSelect: (key: string) => void
}

export function HelperLogsPanel({
  appName,
  helpers,
  selected,
  onSelect,
}: HelperLogsPanelProps) {
  const { t } = useTranslation('appContainers')
  const helper =
    helpers.find((h) => helperKey(h) === selected) ??
    helpers.find((h) => h.state === 'failed') ??
    helpers[0]
  if (!helper) return null
  return (
    <div className="flex h-full flex-col gap-2">
      <div className="flex flex-wrap gap-1.5">
        {helpers.map((h) => (
          <Button
            key={helperKey(h)}
            size="sm"
            variant={h === helper ? 'default' : 'outline'}
            aria-pressed={h === helper}
            onClick={() => {
              onSelect(helperKey(h))
            }}
          >
            {h.name}
            {h.replica > 0 ? ` #${h.replica}` : ''}
            {` (${t(`helpers.state.${h.state}`)})`}
          </Button>
        ))}
      </div>
      <HelperLog appName={appName} helper={helper} />
    </div>
  )
}

function HelperLog({
  appName,
  helper,
}: {
  appName: string
  helper: AppHelper
}) {
  const { t } = useTranslation('appContainers')
  const { data, error, isPending } = useQuery(
    helperLogsQueryOptions(appName, helper),
  )
  if (error) {
    return <p className="text-sm text-destructive">{error.message}</p>
  }
  if (isPending) {
    return (
      <p className="text-sm text-muted-foreground">{t('helpers.loading')}</p>
    )
  }
  if (data.length === 0) {
    return <p className="text-sm text-muted-foreground">{t('helpers.empty')}</p>
  }
  return (
    <pre className="min-h-64 flex-1 overflow-auto rounded-md border bg-muted p-3 font-mono text-xs whitespace-pre-wrap">
      {data.map((l) => l.message).join('\n')}
    </pre>
  )
}

// ref: d21f72d8a20c
