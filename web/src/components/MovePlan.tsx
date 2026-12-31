import { useTranslation } from 'react-i18next'
import { StatusPill } from '@/components/kit'
import { moveSteps } from '../lib/moveSteps'

export function MovePlan({
  appName,
  volumeNames,
}: {
  appName: string
  volumeNames: string[]
}) {
  const { t } = useTranslation('panelCopy')
  return (
    <div className="space-y-2 rounded-md border border-border p-3 text-xs">
      <div className="flex items-center gap-2">
        <p className="font-medium text-foreground">{t('move.plan')}</p>
        <StatusPill tone="warning" label={t('move.downtime')} size="sm" />
      </div>
      <ol className="list-decimal space-y-0.5 pl-4 text-muted-foreground">
        {moveSteps(appName, volumeNames).map((s) => (
          <li key={s}>{s}</li>
        ))}
      </ol>
      <p className="text-muted-foreground">{t('move.duration')}</p>
      <p className="text-muted-foreground">{t('move.noRollback')}</p>
    </div>
  )
}
