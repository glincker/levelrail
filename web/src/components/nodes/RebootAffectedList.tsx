import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { useNodeDrainPlan } from '../../queries/nodeMoves'
import { LoadError } from '../LoadError'

/** RebootAffectedList names what goes down with the server, before the reboot is confirmed. */
export function RebootAffectedList({
  nodeId,
  onOpenDrains,
}: Readonly<{ nodeId: string; onOpenDrains: () => void }>) {
  const { t } = useTranslation('nodeResume')
  const plan = useNodeDrainPlan(nodeId, '', true)

  if (plan.isPending) {
    return (
      <p role="status" className="text-xs text-muted-foreground">
        {t('reboot.loading')}
      </p>
    )
  }
  if (plan.isError) {
    return (
      <LoadError
        title={t('reboot.failed')}
        error={plan.error}
        onRetry={() => void plan.refetch()}
      />
    )
  }
  if (plan.data.items.length === 0) {
    return <p className="text-xs text-muted-foreground">{t('reboot.empty')}</p>
  }
  return (
    <div role="alert" className="space-y-1 rounded-md border p-2 text-xs">
      <p className="font-medium text-tone-warning">{t('reboot.title')}</p>
      <ul className="max-h-32 overflow-y-auto">
        {plan.data.items.map((it) => (
          <li key={`${it.kind}/${it.name}`} className="break-all">
            <span className="text-muted-foreground">{it.kind}</span> {it.name}
          </li>
        ))}
      </ul>
      <p className="text-muted-foreground">{t('reboot.hint')}</p>
      <Button type="button" size="sm" variant="outline" onClick={onOpenDrains}>
        {t('reboot.openDrains')}
      </Button>
    </div>
  )
}

// ref: f4a800f3c16c
