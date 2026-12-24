import { useTranslation } from 'react-i18next'
import { Link } from '@tanstack/react-router'
import { cn } from '@/lib/utils'
import { buttonVariants } from '@/components/ui/button'
import type {
  PreviewCheckStatus,
  PreviewDomainCheck,
} from '../../queries/previewDomain'

const STATE_TONE: Record<PreviewCheckStatus, string> = {
  ok: 'text-tone-success',
  failed: 'text-tone-danger',
  skipped: 'text-muted-foreground',
}

const STEP_KEYS = {
  credential: 'steps.credential',
  token: 'steps.token',
  zones: 'steps.zones',
  zone: 'steps.zone',
  dns_edit: 'steps.dns_edit',
} as const

function isStep(id: string): id is keyof typeof STEP_KEYS {
  return id in STEP_KEYS
}

// Plain checklist: one line per step, the reason and next action only where useful.
export function PreviewCheckList({ check }: { check: PreviewDomainCheck }) {
  const { t } = useTranslation('previewDomain')
  const failed = (id: string) =>
    check.steps.some((s) => s.id === id && s.status === 'failed')
  const noCredential = failed('credential')
  return (
    <div className="space-y-2">
      <h4 className="text-sm font-medium">{t('steps.title')}</h4>
      <ul className="space-y-1.5 text-sm">
        {check.steps.map((s) => (
          <li key={s.id}>
            <div className="flex flex-wrap items-baseline gap-x-2">
              <span className="font-medium">
                {isStep(s.id) ? t(STEP_KEYS[s.id]) : s.id}
              </span>
              <span className={cn('text-sm', STATE_TONE[s.status])}>
                {t(`stepState.${s.status}`)}
              </span>
            </div>
            {s.status === 'ok' ? null : (
              <p className="text-sm text-muted-foreground">{s.reason}</p>
            )}
            {s.status === 'failed' && s.next_action ? (
              <p className="text-sm">
                {t('nextAction', { action: s.next_action })}
              </p>
            ) : null}
          </li>
        ))}
      </ul>
      {noCredential ? <ConnectProvider /> : null}
      {failed('token') ? <ProvidersButton /> : null}
      {check.zones_seen && check.zones_seen.length > 0 ? (
        <p className="text-sm text-muted-foreground">
          {t('zonesSeen', { zones: check.zones_seen.join(', ') })}
        </p>
      ) : null}
      {check.leftover_probe ? (
        <p className="text-sm text-tone-danger" role="alert">
          {t('probeLeft', { name: check.leftover_probe })}
        </p>
      ) : null}
      {check.warnings?.map((w) => (
        <p key={w} className="text-sm text-muted-foreground">
          {w}
        </p>
      ))}
    </div>
  )
}

function ProvidersButton() {
  const { t } = useTranslation('previewDomain')
  return (
    <Link to="/settings/platform/dns-providers" className={buttonVariants()}>
      {t('noCredential.action')}
    </Link>
  )
}

// Links to where Cloudflare and Route53 are connected today, no token form here.
export function ConnectProvider() {
  const { t } = useTranslation('previewDomain')
  return (
    <div className="space-y-1">
      <p className="text-sm font-medium">{t('noCredential.title')}</p>
      <p className="text-sm text-muted-foreground">{t('noCredential.body')}</p>
      <ProvidersButton />
    </div>
  )
}
