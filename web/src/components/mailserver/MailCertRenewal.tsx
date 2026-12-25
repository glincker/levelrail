import { useCallback, useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { ModalShell } from '@/components/ui/modal-shell'
import { formatDateTime } from '@/lib/formatDate'
import { useStepUpGate } from '../../hooks/useStepUpGate'
import {
  mailCertKey,
  mailCertScope,
  planMailCert,
  startMailCert,
  useMailCert,
  type MailCert,
  type MailCertFacts,
  type MailCertPlan,
} from '../../queries/mailCert'
import { StepUpDialog } from '../env/StepUpDialog'
import { MailCertLeftOn } from './MailCertCard'

const day = { dateStyle: 'long' } as const
const known = new Set([
  'enabled',
  'disabled',
  'old',
  'new',
  'now',
  'window',
  'trusted',
  'untrusted',
])

/** Shows what must be true and what changes, then follows the run it started. */
export default function MailCertRenewal({
  cert,
  onClose,
}: {
  cert: MailCert
  onClose: () => void
}) {
  const { t } = useTranslation('mailCertRenewal')
  const qc = useQueryClient()
  const live = useMailCert().data ?? cert
  const [autoRenew, setAutoRenew] = useState(true)
  const [restartNow, setRestartNow] = useState(false)
  const [portOpen, setPortOpen] = useState(false)
  const [typed, setTyped] = useState<string | null>(null)
  const [email, setEmail] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [run, setRun] = useState<{ id: string; off: boolean } | null>(null)

  const request = {
    app: cert.app,
    auto_renew: autoRenew,
    restart_now: restartNow,
    ...(email ? { email } : {}),
  }
  const plan = useQuery({
    queryKey: ['mail', 'cert-plan', request],
    queryFn: () => planMailCert(request),
    enabled: !run,
    gcTime: 0,
    staleTime: Infinity,
    retry: false,
  })
  const { refetch } = plan
  const onError = useCallback(
    (e: unknown) => {
      setError(e instanceof Error ? e.message : String(e))
      // What is shown must be what gets confirmed.
      void refetch()
    },
    [refetch],
  )
  const gate = useStepUpGate(onError)
  const shown = plan.isError ? undefined : plan.data
  const portFails = shown?.checks.some(
    (c) => c.code === 'ports' && c.state === 'fail',
  )
  const blocked = shown?.checks.some(
    (c) => c.state === 'fail' && !(c.code === 'ports' && portOpen),
  )
  const asksEmail =
    shown?.email !== undefined ||
    shown?.checks.some((c) => c.code === 'email' && c.state === 'fail')
  const off = !autoRenew && cert.renewal?.auto_renew === true

  const start = async () => {
    if (!shown) return
    setBusy(true)
    setError(null)
    await gate.guard(mailCertScope(cert.app), async () => {
      const res = await startMailCert(
        { ...request, ...(portOpen ? { acknowledge: ['ports'] } : {}) },
        shown.plan_hash,
      )
      // The first look must already know this run, not the one before it.
      qc.setQueryData<MailCert>(mailCertKey, (old) => ({
        ...(old ?? cert),
        renewal: res.renewal,
      }))
      setRun({ id: res.run_id, off })
      void qc.invalidateQueries({ queryKey: mailCertKey })
    })
    setBusy(false)
  }

  return (
    <>
      <ModalShell
        open
        onOpenChange={(next) => {
          if (!next && !busy) onClose()
        }}
        size="lg"
        title={t('title', { host: cert.hostname })}
        subtitle={run ? undefined : t('subtitle')}
        footer={
          <>
            <Button variant="outline" disabled={busy} onClick={onClose}>
              {t('close')}
            </Button>
            {run ? null : (
              <>
                <Button
                  variant="outline"
                  disabled={busy || plan.isFetching}
                  onClick={() => {
                    setError(null)
                    void refetch()
                  }}
                >
                  {t('checkAgain')}
                </Button>
                <Button
                  disabled={busy || plan.isFetching || !shown || blocked}
                  writeAction
                  onClick={() => void start()}
                >
                  {off ? t('turnOff') : t('start')}
                </Button>
              </>
            )}
          </>
        }
      >
        <div className="space-y-4 text-sm">
          {error ? (
            <p role="alert" className="text-tone-danger">
              {error}
            </p>
          ) : null}
          {run ? (
            <Progress cert={live} run={run} />
          ) : (
            <>
              {off ? (
                <p>{t('offNote')}</p>
              ) : (
                <section className="space-y-1">
                  <h3 className="font-medium">{t('needTitle')}</h3>
                  <ul className="list-disc space-y-1 ps-5 text-muted-foreground">
                    <li>{t('needDns', { host: cert.hostname })}</li>
                    <li>{t('needPort')}</li>
                    <li>{t('needMail')}</li>
                  </ul>
                </section>
              )}
              <div className="space-y-2">
                <label className="flex items-start gap-2">
                  <Checkbox
                    checked={autoRenew}
                    disabled={busy}
                    onCheckedChange={(v) => setAutoRenew(v === true)}
                  />
                  <span>
                    {t('autoRenew')}
                    <span className="block text-xs text-muted-foreground">
                      {t('autoRenewHint')}
                    </span>
                  </span>
                </label>
                {shown && !off && !shown.in_window ? (
                  <label className="flex items-start gap-2">
                    <Checkbox
                      checked={restartNow}
                      disabled={busy}
                      onCheckedChange={(v) => setRestartNow(v === true)}
                    />
                    <span>
                      {t('restartNow')}
                      <span className="block text-xs text-muted-foreground">
                        {t('window', { window: shown.restart_window })}
                      </span>
                    </span>
                  </label>
                ) : null}
                {portFails ? (
                  <label className="flex items-start gap-2">
                    <Checkbox
                      checked={portOpen}
                      disabled={busy}
                      onCheckedChange={(v) => setPortOpen(v === true)}
                    />
                    {t('portOpen')}
                  </label>
                ) : null}
                {asksEmail || typed !== null ? (
                  <label className="block space-y-1">
                    <span>{t('email')}</span>
                    <Input
                      type="email"
                      autoComplete="email"
                      value={typed ?? shown?.email ?? ''}
                      disabled={busy}
                      onChange={(e) => setTyped(e.target.value)}
                      onBlur={() => setEmail(typed?.trim() ?? '')}
                    />
                    <span className="block text-xs text-muted-foreground">
                      {t('emailHint')}
                    </span>
                  </label>
                ) : null}
              </div>
              {plan.isError ? (
                <p role="alert" className="text-tone-danger">
                  {plan.error.message}
                </p>
              ) : shown ? (
                <PlanView plan={shown} />
              ) : (
                <p className="text-muted-foreground">{t('reading')}</p>
              )}
            </>
          )}
        </div>
      </ModalShell>
      <StepUpDialog
        scope={gate.pending?.scope ?? null}
        onVerified={() => {
          void gate.onVerified()
        }}
        onCancel={gate.cancel}
      />
    </>
  )
}

function PlanView({ plan }: { plan: MailCertPlan }) {
  const { t } = useTranslation('mailCertRenewal')
  const facts = (f?: MailCertFacts) =>
    f ? `${f.issuer ?? ''}, ${formatDateTime(f.not_after, day)}` : ''
  const value = (raw: string) =>
    raw === '' ? t('none') : known.has(raw) ? t(`value.${raw}`) : raw
  return (
    <>
      {plan.checks.length > 0 ? (
        <section className="space-y-1">
          <h3 className="font-medium">{t('checksTitle')}</h3>
          <ul className="space-y-1">
            {plan.checks.map((c) => (
              <li key={c.code} className="flex items-start gap-2">
                <Badge
                  variant={
                    c.state === 'fail'
                      ? 'destructive'
                      : c.state === 'warn'
                        ? 'outline'
                        : 'muted'
                  }
                >
                  {t(`check.${c.state}`)}
                </Badge>
                <span className="min-w-0 break-words">
                  {c.detail}
                  {c.fix && c.state !== 'pass' ? (
                    <span className="block text-muted-foreground">{c.fix}</span>
                  ) : null}
                </span>
              </li>
            ))}
          </ul>
        </section>
      ) : null}
      <section className="space-y-1">
        <h3 className="font-medium">{t('changesTitle')}</h3>
        {plan.changes.length === 0 ? <p>{t('nothing')}</p> : null}
        <dl className="space-y-1">
          {plan.changes.map((c) => (
            <div key={c.code}>
              <dt>{t(`change.${c.code}`)}</dt>
              <dd className="break-words text-muted-foreground">
                <span>
                  {c.code === 'certificate' && plan.current
                    ? facts(plan.current)
                    : value(c.before)}
                </span>
                <span aria-hidden="true">{' > '}</span>
                <span className="text-foreground">
                  {c.code === 'certificate' && plan.held
                    ? facts(plan.held)
                    : value(c.after)}
                </span>
              </dd>
            </div>
          ))}
        </dl>
      </section>
      {plan.needs_admin ? (
        <p className="text-muted-foreground">{t('admin')}</p>
      ) : null}
    </>
  )
}

/** Reads the state of exactly this run, never the result of an earlier one. */
function Progress({
  cert,
  run,
}: {
  cert: MailCert
  run: { id: string; off: boolean }
}) {
  const { t } = useTranslation('mailCertRenewal')
  const st = cert.renewal
  if (run.off) {
    return (
      <div role="status" className="space-y-1">
        <p>{t('offDone')}</p>
        {st ? <MailCertLeftOn state={st} /> : null}
      </div>
    )
  }
  if (!st || st.run_id !== run.id) return <p role="status">{t('replaced')}</p>
  if (st.phase === 'failed') {
    return (
      <div role="alert" className="space-y-1 text-tone-danger">
        <p>{t(`fail.${st.failure_code ?? 'install_failed'}`)}</p>
        {st.failure_detail ? (
          <p className="break-words">{st.failure_detail}</p>
        ) : null}
        <MailCertLeftOn state={st} />
      </div>
    )
  }
  if (st.phase === 'scheduled') {
    return (
      <p role="status">
        {t('scheduled', { date: formatDateTime(st.next_try_at) })}
      </p>
    )
  }
  if (st.pending) {
    return (
      <div role="status" className="space-y-1">
        <p>
          {st.phase === 'installing'
            ? t('running.installing')
            : t('running.ordering')}
        </p>
        <p className="text-muted-foreground">{t('leave')}</p>
      </div>
    )
  }
  return (
    <div role="status" className="space-y-1">
      <p>
        {t('done', {
          host: cert.hostname,
          date: formatDateTime(cert.not_after, day),
        })}{' '}
        {st.auto_renew ? t('doneAuto') : t('doneOnce')}
      </p>
      <MailCertLeftOn state={st} />
    </div>
  )
}

// ref: 8e6cc543eab7
