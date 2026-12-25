import { useTranslation } from 'react-i18next'
import { RefreshCwGlassIcon, ShieldGlassIcon } from '@thesvg/ui-react'
import { SilenceMenu } from '@/components/attention/SilenceMenu'
import { ExplainCheck } from '@/components/CheckDetail'
import { useSnoozed } from '@/components/shell/snoozeStore'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { GlassTile, type GlassTileTone } from '@/components/ui/glass-tile'
import { InfoTip } from '@/components/ui/info-tip'
import { SectionCard } from '@/components/ui/section-card'
import type { DoctorCheck, DoctorCheckStatus } from '../../queries/systemDoctor'
import { useRecheckFirewall } from './useRecheckFirewall'

const STATUS: Record<
  DoctorCheckStatus,
  {
    tone: GlassTileTone
    badge: 'success' | 'warning' | 'destructive' | 'muted'
  }
> = {
  ok: { tone: 'success', badge: 'success' },
  warn: { tone: 'warning', badge: 'warning' },
  fail: { tone: 'danger', badge: 'destructive' },
  unknown: { tone: 'muted', badge: 'muted' },
}

/** The host's own preflight check. `quiet` moves a message the page already states into the info tip. */
export function LiveStatusCard({
  check,
  quiet,
}: {
  check: DoctorCheck
  quiet: boolean
}) {
  const { t } = useTranslation('settings')
  const { t: tf } = useTranslation('fixit')
  const { recheck, pending } = useRecheckFirewall()
  const { isSnoozed } = useSnoozed()
  const silenceKey = `doctor:${check.name}`
  const meta = STATUS[check.status]

  return (
    <SectionCard
      title={t('firewallRules.liveStatus')}
      help={
        <InfoTip label={t('firewallRules.liveStatus')}>
          <p>{t('firewallRules.liveStatusNote')}</p>
          {quiet ? <p className="mt-2">{check.message}</p> : null}
        </InfoTip>
      }
    >
      <div className="flex items-start gap-3">
        <GlassTile tone={meta.tone}>
          <ShieldGlassIcon />
        </GlassTile>
        <div className="min-w-0 flex-1">
          <div className="flex flex-wrap items-center gap-2">
            <p className="text-sm font-medium wrap-anywhere">{check.name}</p>
            <Badge
              variant={isSnoozed(silenceKey) ? 'muted' : meta.badge}
              data-testid="firewall-check-status"
            >
              {t(`firewallRules.checkStatus.${check.status}`)}
            </Badge>
          </div>
          {quiet ? null : (
            <p className="text-xs wrap-anywhere text-muted-foreground">
              {check.message}
            </p>
          )}
          {check.evidence ? (
            <p className="font-mono text-xs wrap-anywhere whitespace-pre-line text-muted-foreground">
              {check.evidence}
            </p>
          ) : null}
        </div>
        {check.status === 'warn' || check.status === 'fail' ? (
          <SilenceMenu
            issueKey={silenceKey}
            severity={check.status === 'fail' ? 'critical' : 'warning'}
            title={check.name}
          />
        ) : null}
      </div>
      <div className="flex flex-wrap items-start justify-between gap-2">
        <ExplainCheck code={check.code} />
        <Button
          type="button"
          size="sm"
          variant="outline"
          className="mt-2"
          disabled={pending}
          onClick={recheck}
        >
          <RefreshCwGlassIcon size="1.4em" aria-hidden="true" />
          {pending ? tf('rechecking') : tf('recheck')}
        </Button>
      </div>
    </SectionCard>
  )
}
