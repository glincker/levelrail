import { useTranslation } from 'react-i18next'
import {
  PencilGlassIcon,
  TrashGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import { BrandIcon } from '@/components/BrandIcon'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  appDomains,
  type AccessApp,
  type AccessIdp,
} from '../../../queries/cloudflareAccess'
import {
  appEveryone,
  appRule,
  decisions,
  idpName,
  sessionLabel,
} from './accessModel'

export function AccessAppCard({
  app,
  idps,
  canWrite,
  writeReason,
  onEdit,
  onDelete,
}: Readonly<{
  app: AccessApp
  idps: AccessIdp[]
  canWrite: boolean
  writeReason: string
  onEdit: () => void
  onDelete: () => void
}>) {
  const { t } = useTranslation('cloudflareHub')
  const rule = appRule(app)
  const extra = appDomains(app).slice(1)
  return (
    <li className="grid gap-2 rounded-xl bg-muted/40 p-3">
      <div className="flex flex-wrap items-center gap-2">
        <BrandIcon name="cloudflare" className="size-4 shrink-0" />
        <h3 className="min-w-0 font-mono text-sm font-medium break-all">
          {app.domain}
        </h3>
        {extra.length > 0 ? (
          <span className="font-mono text-xs break-all text-muted-foreground">
            {extra.join(', ')}
          </span>
        ) : null}
        {app.name && app.name !== app.domain ? (
          <span className="text-xs text-muted-foreground">{app.name}</span>
        ) : null}
        {app.levelrail_managed ? (
          <Badge variant="info">{t('access.managed')}</Badge>
        ) : null}
        {app.app ? (
          <Badge variant="muted">
            {t('access.linkedApp', { name: app.app.name })}
          </Badge>
        ) : null}
        <div className="ml-auto flex flex-wrap items-center gap-1">
          {canWrite ? null : (
            <span className="text-xs text-muted-foreground">{writeReason}</span>
          )}
          <Button
            type="button"
            size="sm"
            variant="ghost"
            disabled={!canWrite}
            onClick={onEdit}
          >
            <PencilGlassIcon />
            {t('access.edit')}
          </Button>
          <Button
            type="button"
            size="sm"
            variant="ghost"
            disabled={!canWrite}
            aria-label={t('access.deleteAria', { domain: app.domain })}
            onClick={onDelete}
          >
            <TrashGlassIcon />
          </Button>
        </div>
      </div>
      <ul
        aria-label={t('access.ruleLabel')}
        className="flex flex-wrap items-center gap-1.5"
      >
        {appEveryone(app) ? (
          <li>
            <Badge variant="warning">
              <TriangleAlertGlassIcon />
              {t('access.everyone')}
            </Badge>
          </li>
        ) : null}
        {rule.emails.map((e) => (
          <li key={`e-${e}`}>
            <Badge variant="muted">{e}</Badge>
          </li>
        ))}
        {rule.email_domains.map((d) => (
          <li key={`d-${d}`}>
            <Badge variant="muted">@{d}</Badge>
          </li>
        ))}
        {rule.idp_ids.map((i) => (
          <li key={`i-${i}`}>
            <Badge variant="muted">{idpName(idps, i)}</Badge>
          </li>
        ))}
        {decisions(app).map((d) => (
          <li key={`x-${d}`}>
            <Badge variant={d === 'bypass' ? 'warning' : 'default'}>
              {t(`access.decision.${d}`)}
            </Badge>
          </li>
        ))}
        <li>
          <Badge variant="outline">
            {t('access.sessionChip', {
              value: sessionLabel(app.session_duration),
            })}
          </Badge>
        </li>
      </ul>
    </li>
  )
}

// ref: a7ffaba9336a
