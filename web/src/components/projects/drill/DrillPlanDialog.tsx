import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { formatSize } from '../../../lib/format'
import { useStartDrill } from '../../../queries/projectDrill'
import type { DrillPlan, DrillPlanItem } from '../../../types/projectDrill'
import { duration, reasonText, type DrillT } from './drillText'

const BLOCKED = [
  'drill_running',
  'drill_running_elsewhere',
  'nothing_to_prove',
  'no_access',
]

function FixLink({ item }: Readonly<{ item: DrillPlanItem }>) {
  const { t } = useTranslation('projectDrill')
  const cls = 'text-xs underline underline-offset-4'
  const code = item.reason_code
  const params = { name: item.name }
  if (code === 'no_health_check' && item.kind === 'app')
    return (
      <Link to="/apps/$name/health" params={params} className={cls}>
        {t('fix.healthCheck', { name: item.name })}
      </Link>
    )
  if (code !== 'no_backup' && code !== 'backup_target_not_drillable')
    return null
  if (code === 'no_backup' && item.kind === 'app' && item.database)
    return (
      <Link
        to="/databases/$name"
        params={{ name: item.database }}
        className={cls}
      >
        {t('fix.backup', { name: item.database })}
      </Link>
    )
  const label = t('fix.backup', { name: item.name })
  if (item.kind === 'database')
    return (
      <Link to="/databases/$name" params={params} className={cls}>
        {label}
      </Link>
    )
  if (item.kind === 'app')
    return (
      <Link to="/apps/$name" params={params} className={cls}>
        {label}
      </Link>
    )
  return (
    <Link to="/storage" className={cls}>
      {label}
    </Link>
  )
}

export function DrillPlanDialog({
  projectId,
  plan,
  onClose,
}: Readonly<{ projectId: string; plan: DrillPlan; onClose: () => void }>) {
  const { t } = useTranslation('projectDrill')
  const text = t as unknown as DrillT
  const start = useStartDrill(projectId)
  const proving = plan.items.filter((i) => i.will_prove)
  const known = proving.every((i) => i.expected_seconds !== null)
  const seconds = proving.reduce((n, i) => n + (i.expected_seconds ?? 0), 0)
  const code = plan.blocked_reason
  const blocked =
    plan.can_start && proving.length > 0
      ? null
      : code && !BLOCKED.includes(code)
        ? code
        : text(`blocked.${code ?? 'nothing_to_prove'}`)
  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
      size="md"
      title={t('plan.title')}
      subtitle={t('plan.subtitle')}
    >
      <p className="text-sm">
        {t('plan.cost', {
          disk:
            plan.disk_needed_bytes === null
              ? t('unknown')
              : formatSize(plan.disk_needed_bytes),
          time:
            known && proving.length > 0
              ? duration(text, seconds)
              : t('unknown'),
        })}
      </p>
      <ul className="divide-y">
        {plan.items.map((item) => (
          <li key={`${item.kind}/${item.name}`} className="space-y-0.5 py-2">
            <p className="text-sm font-medium wrap-anywhere">
              {item.name}{' '}
              <span className="font-normal text-muted-foreground">
                ({t(`kind.${item.kind}`)})
              </span>
            </p>
            <p className="text-xs">
              {item.will_prove
                ? t(`plan.method.${item.method ?? 'backup_drill'}`)
                : t('plan.notProven', {
                    reason: reasonText(text, item.reason_code),
                  })}
            </p>
            {item.will_prove ? null : <FixLink item={item} />}
          </li>
        ))}
      </ul>
      <p className="text-xs text-muted-foreground">{t('limits')}</p>
      <ModalFooter
        status={
          start.isError ? (
            <span role="alert" className="text-destructive">
              {start.error.message}
            </span>
          ) : blocked ? (
            <span>{blocked}</span>
          ) : null
        }
      >
        <Button type="button" variant="ghost" onClick={onClose}>
          {t('plan.cancel')}
        </Button>
        <Button
          type="button"
          disabled={blocked !== null || start.isPending}
          onClick={() => {
            start.mutate(undefined, { onSuccess: onClose })
          }}
        >
          {t('plan.start')}
        </Button>
      </ModalFooter>
    </ModalShell>
  )
}

// ref: 237f6a217922
