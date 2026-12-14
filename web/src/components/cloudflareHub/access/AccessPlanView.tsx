import { useTranslation } from 'react-i18next'
import { TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import type { AccessPlan } from '../../../queries/cloudflareAccess'
import { sessionLabel } from './accessModel'

const show = (v: unknown): string => {
  if (Array.isArray(v)) return v.length === 0 ? '-' : v.join(', ')
  if (v === null || v === undefined || v === '') return '-'
  if (typeof v === 'object') return JSON.stringify(v)
  return typeof v === 'string' ? v : `${v as number | boolean}`
}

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

// Plain-words rendering of the server dry-run plan.
export function AccessPlanView({ result }: Readonly<{ result: AccessPlan }>) {
  const { t } = useTranslation('cloudflareHub')
  const { plan, critical } = result
  return (
    <section className="grid gap-2" aria-label={t('access.plan.title')}>
      <h3 className="flex items-center gap-2 text-xs font-medium">
        {t('access.plan.title')}
        {critical ? (
          <Badge variant="destructive">{t('access.plan.critical')}</Badge>
        ) : null}
      </h3>
      <dl className="grid gap-0.5">
        {plan.create ? (
          <>
            <Row label={t('access.plan.domain')}>
              <span className="font-mono">{plan.create.domain}</span>
            </Row>
            {plan.create.name ? (
              <Row label={t('access.plan.name')}>{plan.create.name}</Row>
            ) : null}
            {plan.create.session_duration ? (
              <Row label={t('access.plan.session')}>
                {sessionLabel(plan.create.session_duration)}
              </Row>
            ) : null}
            <Row label={t('access.plan.rule')}>
              {show([
                ...plan.create.rule.emails,
                ...plan.create.rule.email_domains,
                ...plan.create.rule.idp_ids,
              ])}
            </Row>
          </>
        ) : null}
        {plan.changes?.map((c) => (
          <Row key={c.field} label={t(`access.field.${c.field}`, c.field)}>
            <span className="text-muted-foreground line-through">
              {show(c.from)}
            </span>{' '}
            {show(c.to)}
          </Row>
        ))}
        {plan.delete ? (
          <Row label={t('access.plan.domain')}>
            <span className="font-mono">{plan.delete.domain}</span>
          </Row>
        ) : null}
      </dl>
      {plan.widens ? (
        <p
          role="alert"
          className="flex items-start gap-2 rounded-md bg-tone-warning-soft p-2 text-sm text-tone-warning"
        >
          <TriangleAlertGlassIcon className="mt-0.5 size-4 shrink-0" />
          {t('access.widenWarning')}
        </p>
      ) : null}
      {plan.exposes?.public ? (
        <p
          role="alert"
          className="flex items-start gap-2 rounded-md bg-tone-danger-soft p-2 text-sm text-tone-danger"
        >
          <TriangleAlertGlassIcon className="mt-0.5 size-4 shrink-0" />
          {t('access.exposesPublic', { domain: plan.exposes.domain })}
        </p>
      ) : null}
    </section>
  )
}

// ref: 0d6ef5e351bf
