import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { GlobeGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { EmptyState } from '@/components/ui/empty-state'
import { Switch } from '@/components/ui/switch'
import { TableSkeleton } from '@/components/ui/table-skeleton'
import { toast } from '@/components/ui/toast'
import { formatDate } from '@/lib/formatDate'
import { useHubStepUp, hubStepUpMessage } from '../../../hooks/useHubStepUp'
import {
  isRegistrarQuiet,
  previewRegistrar,
  useRegistrarDomains,
  useRegistrarUpdate,
  type RegistrarDomain,
  type RegistrarPatch,
} from '../../../queries/cloudflareRegistrar'
import { expiryState, useCertWarnDays } from '../certs/certModel'
import type { CloudflareTabProps } from '../tabRegistry'

function DomainRow({
  domain,
  warnDays,
  busy,
  onChange,
}: Readonly<{
  domain: RegistrarDomain
  warnDays: number
  busy: boolean
  onChange: (patch: RegistrarPatch) => void
}>) {
  const { t } = useTranslation('cloudflareHub')
  const state = expiryState(domain.expires_at, warnDays)
  const renewId = `cf-reg-renew-${domain.name}`
  const lockId = `cf-reg-lock-${domain.name}`
  return (
    <li className="flex flex-wrap items-center gap-x-5 gap-y-2 rounded-lg bg-muted/40 px-3 py-2 text-sm">
      <span className="min-w-40 flex-1 font-medium">{domain.name}</span>
      <Badge variant="muted">{domain.status}</Badge>
      <span
        className={
          state === 'ok'
            ? 'text-xs text-muted-foreground'
            : 'text-xs text-tone-warning'
        }
      >
        {state === 'expired'
          ? t('registrar.expired', { date: formatDate(domain.expires_at) })
          : t('registrar.expires', { date: formatDate(domain.expires_at) })}
      </span>
      <span className="flex items-center gap-2">
        <Switch
          id={renewId}
          size="sm"
          checked={domain.auto_renew}
          disabled={busy}
          aria-label={t('registrar.autoRenew')}
          onCheckedChange={(v) => onChange({ auto_renew: v })}
        />
        <label htmlFor={renewId} className="text-xs">
          {t('registrar.autoRenew')}
        </label>
      </span>
      <span className="flex items-center gap-2">
        <Switch
          id={lockId}
          size="sm"
          checked={domain.locked}
          disabled={busy}
          aria-label={t('registrar.locked')}
          onCheckedChange={(v) => onChange({ locked: v })}
        />
        <label htmlFor={lockId} className="text-xs">
          {t('registrar.locked')}
        </label>
      </span>
      <Badge variant={domain.privacy ? 'success' : 'muted'}>
        {domain.privacy ? t('registrar.privacyOn') : t('registrar.privacyOff')}
      </Badge>
    </li>
  )
}

export default function RegistrarTab({ canWrite }: CloudflareTabProps) {
  const { t } = useTranslation('cloudflareHub')
  const list = useRegistrarDomains()
  const update = useRegistrarUpdate()
  const warnDays = useCertWarnDays()
  const [error, setError] = useState('')
  const [busyName, setBusyName] = useState('')
  const stepUp = useHubStepUp('cloudflare', (e) =>
    setError(hubStepUpMessage(e, t)),
  )

  const change = async (name: string, patch: RegistrarPatch) => {
    setError('')
    setBusyName(name)
    try {
      const plan = await previewRegistrar(name, patch)
      const apply = async () => {
        await update.mutateAsync({ name, patch })
        toast.add({ type: 'success', title: t('registrar.saved') })
      }
      await stepUp.settle(
        apply,
        plan?.step_up?.required ? plan.step_up.reason : undefined,
        plan?.step_up?.required === true,
      )
    } catch (e) {
      setError(hubStepUpMessage(e, t))
    } finally {
      setBusyName('')
    }
  }

  if (list.isPending) return <TableSkeleton columnCount={3} />
  if (list.isError) {
    return (
      <p role="status" className="text-sm text-muted-foreground">
        {isRegistrarQuiet(list.error)
          ? t('registrar.unavailable')
          : t('registrar.loadError')}
      </p>
    )
  }
  const domains = list.data.domains
  return (
    <div className="grid gap-3">
      <div className="flex flex-wrap items-center gap-2">
        <Badge variant="info">{t('beta')}</Badge>
        <p className="text-xs text-muted-foreground">{t('registrar.note')}</p>
      </div>
      {domains.length === 0 ? (
        <EmptyState
          icon={<GlobeGlassIcon className="size-6" />}
          title={t('registrar.empty')}
          description={t('registrar.emptyBody')}
        />
      ) : (
        <ul aria-label={t('tabs.registrar')} className="grid gap-1.5">
          {domains.map((d) => (
            <DomainRow
              key={d.name}
              domain={d}
              warnDays={warnDays}
              busy={busyName === d.name || !canWrite}
              onChange={(p) => void change(d.name, p)}
            />
          ))}
        </ul>
      )}
      <div aria-live="polite">
        {error ? (
          <p role="alert" className="text-sm text-destructive">
            {error}
          </p>
        ) : null}
      </div>
      {stepUp.dialog}
    </div>
  )
}

// ref: 90b685395182
