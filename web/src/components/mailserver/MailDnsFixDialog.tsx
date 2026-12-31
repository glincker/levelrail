import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { ModalShell } from '@/components/ui/modal-shell'
import {
  applyMailDns,
  planMailDns,
  type MailDnsSpec,
  type MailPlanChange,
} from '../../queries/mailDns'
import type { MailCauseGroup } from '../../queries/mailDelivery'

/** The existing mail DNS plan for one sending domain: old and new values first, then apply. */
export default function MailDnsFixDialog({
  spec,
  groups,
  canRetry,
  onRetry,
  onClose,
}: {
  spec: MailDnsSpec
  groups: MailCauseGroup[]
  canRetry: boolean
  onRetry: (group: MailCauseGroup) => void
  onClose: () => void
}) {
  const { t } = useTranslation('mailDelivery')
  // Kinds the user agreed to replace, with the warning that was shown for each.
  const [agreed, setAgreed] = useState<Record<string, string>>({})
  const replace = Object.keys(agreed).sort()
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [applied, setApplied] = useState<number | null>(null)
  const request: MailDnsSpec =
    replace.length > 0 ? { ...spec, replace_existing: replace } : spec
  const plan = useQuery({
    queryKey: ['mail', 'delivery-dns-plan', request],
    queryFn: ({ signal }) => planMailDns(request, signal),
    gcTime: 0,
    staleTime: Infinity,
    retry: false,
  })
  const changes = (plan.data?.changes ?? []).filter(
    (c) => c.action !== 'unchanged',
  )

  const apply = async () => {
    if (!plan.data) return
    setBusy(true)
    setError(null)
    try {
      const result = await applyMailDns(request, plan.data.hash)
      setApplied(result.applied)
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
      await plan.refetch()
    }
    setBusy(false)
  }
  const toggle = (change: MailPlanChange, on: boolean) =>
    setAgreed((prev) => {
      const next = { ...prev }
      if (on) next[change.kind] = change.reason ?? ''
      else delete next[change.kind]
      return next
    })
  const refusals = (plan.data?.refusals ?? []).filter(
    (r) => !changes.some((c) => c.reason === r),
  )

  return (
    <ModalShell
      open
      onOpenChange={(next) => {
        if (!next && !busy) onClose()
      }}
      size="lg"
      title={t('fixDns', { domain: spec.domain })}
      subtitle={t('dns.subtitle')}
      footer={
        applied !== null ? (
          <Button variant="outline" onClick={onClose}>
            {t('close')}
          </Button>
        ) : (
          <>
            <Button variant="outline" disabled={busy} onClick={onClose}>
              {t('cancel')}
            </Button>
            <Button
              disabled={
                busy ||
                plan.isFetching ||
                !plan.data ||
                plan.data.blocked ||
                changes.length === 0
              }
              onClick={() => void apply()}
            >
              {t('dns.apply')}
            </Button>
          </>
        )
      }
    >
      <div className="space-y-3 text-sm">
        {error && (
          <p role="alert" className="text-tone-danger">
            {error}
          </p>
        )}
        {applied !== null ? (
          <>
            <p role="status">{t('dns.applied', { total: applied })}</p>
            {canRetry &&
              groups
                .filter((g) => !g.retry_at)
                .map((g) => (
                  <Button
                    key={g.cause}
                    size="sm"
                    variant="outline"
                    onClick={() => onRetry(g)}
                  >
                    {t('dns.sendDomain', {
                      cause: t(`cause.${g.cause}.title`),
                      domain: spec.domain,
                    })}
                  </Button>
                ))}
          </>
        ) : plan.isPending ? (
          <p className="text-muted-foreground">{t('reading')}</p>
        ) : plan.isError ? (
          <p role="alert" className="text-tone-danger">
            {plan.error.message}
          </p>
        ) : (
          <>
            {plan.data.delegation_warning && (
              <p role="alert" className="text-tone-warning">
                {t('dns.undelegated')} {plan.data.delegation_reason}
              </p>
            )}
            {refusals.map((r) => (
              <p key={r} role="alert" className="text-tone-danger">
                {r}
              </p>
            ))}
            {changes.length === 0 && <p>{t('dns.nothing')}</p>}
            <ul className="space-y-3">
              {changes.map((c) => (
                <ChangeRow
                  key={`${c.set.type}|${c.set.name}|${c.kind}`}
                  change={c}
                  warning={agreed[c.kind]}
                  busy={busy}
                  onReplace={(on) => toggle(c, on)}
                />
              ))}
            </ul>
            {(plan.data.notes ?? []).map((n) => (
              <p key={n.code} className="text-xs text-muted-foreground">
                {n.message}
              </p>
            ))}
          </>
        )}
      </div>
    </ModalShell>
  )
}

function ChangeRow({
  change,
  warning,
  busy,
  onReplace,
}: {
  change: MailPlanChange
  // Set once the user agreed to replace the old value.
  warning: string | undefined
  busy: boolean
  onReplace: (on: boolean) => void
}) {
  const { t } = useTranslation('mailDelivery')
  const replaced = warning !== undefined
  const reason = warning || change.reason
  return (
    <li className="space-y-1">
      <div className="flex flex-wrap items-center gap-2">
        <Badge variant={change.action === 'refused' ? 'destructive' : 'info'}>
          {t(`dns.action.${change.action}`)}
        </Badge>
        <span className="font-mono text-xs break-all">
          {change.set.type} {change.set.name}
        </span>
      </div>
      <dl className="grid grid-cols-[auto_1fr] gap-x-3 gap-y-1 text-xs">
        {change.before && (
          <>
            <dt className="text-muted-foreground">{t('dns.old')}</dt>
            <dd className="font-mono break-all">
              {change.before.values.join(' | ')}
            </dd>
          </>
        )}
        <dt className="text-muted-foreground">{t('dns.new')}</dt>
        <dd className="font-mono break-all">{change.set.values.join(' | ')}</dd>
      </dl>
      {reason && <p className="text-xs text-muted-foreground">{reason}</p>}
      {(change.action === 'refused' || replaced) && (
        <label className="flex items-center gap-2 text-xs">
          <Checkbox
            checked={replaced}
            disabled={busy}
            onCheckedChange={(v) => onReplace(v === true)}
          />
          {t('dns.replace')}
        </label>
      )}
    </li>
  )
}

// ref: c4f00265b456
