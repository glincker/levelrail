import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { formatSize } from '@/lib/format'
import type { R2Plan } from '../../../queries/cloudflareR2'

function Row({
  label,
  children,
}: Readonly<{ label: string; children: React.ReactNode }>) {
  return (
    <div className="flex flex-wrap items-baseline justify-between gap-x-3 rounded-md bg-muted/60 px-2 py-1">
      <dt className="text-xs text-muted-foreground">{label}</dt>
      <dd className="text-xs break-all">{children}</dd>
    </div>
  )
}

// Renders the server dry-run plan in plain words; only fields the plan carries are shown.
export function R2PlanView({ result }: Readonly<{ result: R2Plan }>) {
  const { t } = useTranslation('cloudflareHub')
  const { plan, critical } = result
  const onOff = (v: boolean) => (v ? t('r2.plan.on') : t('r2.plan.off'))
  const domain = plan.domain
  const connection = plan.connection_test ?? result.connection_test
  return (
    <section className="grid gap-2" aria-label={t('r2.plan.title')}>
      <h3 className="flex items-center gap-2 text-xs font-medium">
        {t('r2.plan.title')}
        {critical ? (
          <Badge variant="destructive">{t('r2.plan.critical')}</Badge>
        ) : null}
      </h3>
      <dl className="grid gap-0.5">
        {plan.create ? (
          <>
            <Row label={t('r2.plan.name')}>
              <span className="font-mono">{plan.create.name}</span>
            </Row>
            <Row label={t('r2.plan.region')}>
              {plan.create.location
                ? t(`r2.location.${plan.create.location}`, plan.create.location)
                : t('r2.locationAuto')}
            </Row>
            <Row label={t('r2.plan.class')}>
              {t(`r2.class.${plan.create.storage_class}`, {
                defaultValue: plan.create.storage_class,
              })}
            </Row>
          </>
        ) : null}
        {plan.delete ? (
          <>
            <Row label={t('r2.plan.bucket')}>
              <span className="font-mono">{plan.delete.bucket}</span>
            </Row>
            <Row label={t('r2.plan.objects')}>{plan.delete.objects}</Row>
            <Row label={t('r2.plan.bytes')}>
              {formatSize(plan.delete.bytes)}
            </Row>
          </>
        ) : null}
        {plan.backup_targets && plan.backup_targets.length > 0 ? (
          <Row label={t('r2.plan.targets')}>
            {plan.backup_targets.map((b) => b.name).join(', ')}
          </Row>
        ) : null}
        {plan.r2_dev ? (
          <Row label={t('r2.plan.r2dev')}>
            {onOff(plan.r2_dev.from)} {'>'} {onOff(plan.r2_dev.to)}
          </Row>
        ) : null}
        {domain ? (
          <>
            <Row label={t('r2.plan.domain')}>
              <span className="font-mono">{domain.domain}</span>
              {', '}
              {t(`r2.plan.action.${domain.action}`)}
            </Row>
            {domain.dns_record ? (
              <Row label={t('r2.plan.dns')}>
                <span className="font-mono">
                  {domain.dns_record.type} {domain.dns_record.name}
                  {' > '}
                  {domain.dns_record.content}
                </span>
              </Row>
            ) : null}
          </>
        ) : null}
        {plan.target ? (
          <>
            <Row label={t('r2.plan.target')}>{plan.target.name}</Row>
            <Row label={t('r2.plan.provider')}>{plan.target.provider}</Row>
            <Row label={t('r2.plan.endpoint')}>
              <span className="font-mono">{plan.target.endpoint}</span>
            </Row>
            <Row label={t('r2.plan.bucket')}>
              <span className="font-mono">{plan.target.bucket}</span>
            </Row>
            <Row label={t('r2.plan.encrypt')}>
              {onOff(plan.target.encrypt_dumps)}
            </Row>
          </>
        ) : null}
        {connection === 'not_tested' ? (
          <Row label={t('r2.plan.connection')}>{t('r2.plan.notTested')}</Row>
        ) : null}
      </dl>
    </section>
  )
}

// ref: 7d390cb94ff5
