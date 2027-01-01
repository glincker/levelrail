import { useCallback, useState, type FormEvent } from 'react'
import { useMutation } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  CircleCheckGlassIcon,
  MessageSquareWarningGlassIcon,
  SendGlassIcon,
} from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { cn } from '@/lib/utils'
import { useErrorText } from '@/lib/errorText'
import { useCanWriteSensitive } from '../../hooks/useCanWriteSensitive'
import { useIsRoot } from '../../hooks/useIsRoot'
import { useStepUpGate } from '../../hooks/useStepUpGate'
import { useMailCert } from '../../queries/mailCert'
import { checkMailDelivery, useMailDelivery } from '../../queries/mailDelivery'
import { useMailDnsChecks, type MailCheckReport } from '../../queries/mailDns'
import {
  useInvalidateMail,
  useMailboxes,
  type MailDomain,
} from '../../queries/mailMailboxes'
import { isMailUp, type MailStatus } from '../../queries/mailStatus'
import {
  systemEmailAction,
  systemEmailStepUp,
  useSystemEmail,
} from '../../queries/mailSystemEmail'
import { StepUpDialog } from '../env/StepUpDialog'
import { Reason } from './mailPanelUi'
import { MAX_CHECKED_DOMAINS, mailDomainNames } from './mailSetup'

const CERT_WARN_DAYS = 14
const EMAIL = /^[^\s@]+@[^\s@]+\.[^\s@]+$/

type State = 'ok' | 'bad' | 'unknown'

const dot: Record<State, string> = {
  ok: 'bg-tone-success',
  bad: 'bg-tone-danger',
  unknown: 'bg-muted-foreground/40',
}

interface Props {
  status: MailStatus
  domains: MailDomain[]
  onDomain: (report: MailCheckReport) => void
  onQueue: () => void
  onCertificate: () => void
  onAddMailbox: () => void
  onSettings: () => void
}

/** The daily answers: is mail leaving, which domains have DNS problems, send a test. */
export function MailDailyPanel({
  status,
  domains,
  onDomain,
  onQueue,
  onCertificate,
  onAddMailbox,
  onSettings,
}: Props) {
  const { t } = useTranslation('mailDaily')
  const up = isMailUp(status)
  const canWrite = useCanWriteSensitive()
  const invalidate = useInvalidateMail()
  const names = mailDomainNames(status, domains)
  const shown = names.slice(0, MAX_CHECKED_DOMAINS)
  const checks = useMailDnsChecks(shown)
  const delivery = useMailDelivery([], up)
  const cert = useMailCert(up).data
  const boxes = useMailboxes(up).data
  const recheck = useMutation({
    mutationFn: () => checkMailDelivery(delivery.data?.app ?? ''),
    onSettled: () => void invalidate(),
  })

  const rows = shown.map((domain, i) => {
    const q = checks[i]
    const failing = q?.data?.items.filter(
      (it) => it.status === 'fail' || it.status === 'warn',
    )
    const state: State = !q?.data?.items.length
      ? 'unknown'
      : failing?.length
        ? 'bad'
        : 'ok'
    return { domain, q, failing, state }
  })
  const badRow = rows.find((r) => r.state === 'bad')
  const dns: State = badRow
    ? 'bad'
    : rows.length && rows.every((r) => r.state === 'ok')
      ? 'ok'
      : 'unknown'

  const port = delivery.data?.check?.checks?.find((c) => c.id === 'port25')
  const port25: State =
    port?.status === 'fail' ? 'bad' : port?.status === 'pass' ? 'ok' : 'unknown'

  const certificate: State =
    cert?.served === undefined
      ? 'unknown'
      : !cert.served || cert.self_signed || cert.days_left < CERT_WARN_DAYS
        ? 'bad'
        : 'ok'

  const inbox: State = !up
    ? 'bad'
    : !Array.isArray(boxes)
      ? 'unknown'
      : boxes.length
        ? 'ok'
        : 'bad'

  const stuck = delivery.data?.queue?.stuck
  const verdict: { state: State; text: string } = !up
    ? { state: 'bad', text: t('verdict.down') }
    : stuck === undefined
      ? { state: 'unknown', text: t('verdict.unknown') }
      : stuck > 0
        ? { state: 'bad', text: t('verdict.stuck', { total: stuck }) }
        : port25 === 'bad'
          ? { state: 'bad', text: t('verdict.blocked') }
          : { state: 'ok', text: t('verdict.clear') }

  const badReport = badRow?.q?.data
  const steps: {
    id: 'dns' | 'port25' | 'certificate' | 'inbox'
    state: State
    action?: { label: string; run: () => void; disabled?: boolean }
  }[] = [
    {
      id: 'dns',
      state: dns,
      action: badReport
        ? { label: t('fix.dns'), run: () => onDomain(badReport) }
        : undefined,
    },
    {
      id: 'port25',
      state: port25,
      action:
        up && port25 !== 'ok' && delivery.data?.app
          ? {
              label: recheck.isPending ? t('fix.checking') : t('fix.port25'),
              run: () => recheck.mutate(),
              disabled: !canWrite || recheck.isPending,
            }
          : undefined,
    },
    {
      id: 'certificate',
      state: certificate,
      action:
        certificate === 'bad'
          ? { label: t('fix.certificate'), run: onCertificate }
          : undefined,
    },
    {
      id: 'inbox',
      state: inbox,
      action:
        up && inbox === 'bad'
          ? { label: t('fix.inbox'), run: onAddMailbox, disabled: !canWrite }
          : undefined,
    },
  ]

  return (
    <section
      aria-label={t('title')}
      className="space-y-2 rounded-lg border border-border bg-card p-2.5"
    >
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex items-center gap-2">
          {verdict.state === 'ok' ? (
            <CircleCheckGlassIcon className="text-tone-success" size="1.4em" />
          ) : (
            <MessageSquareWarningGlassIcon size="1.4em" />
          )}
          <p role="status" className="text-sm font-medium">
            {verdict.text}
          </p>
          {stuck ? (
            <Button size="xs" variant="outline" onClick={onQueue}>
              {t('showWhy')}
            </Button>
          ) : null}
        </div>
        {up ? <SendTest onSettings={onSettings} /> : null}
      </div>
      <ol
        aria-label={t('path')}
        className="grid grid-cols-2 gap-2 lg:grid-cols-4"
      >
        {steps.map((s) => (
          <li
            key={s.id}
            className="flex min-w-0 items-center gap-1.5 rounded-md border border-border px-2 py-1 text-xs"
          >
            <span
              aria-hidden="true"
              className={cn('size-2 shrink-0 rounded-full', dot[s.state])}
            />
            <span className="shrink-0 font-medium">{t(`step.${s.id}`)}</span>
            <span
              className="min-w-0 flex-1 truncate text-muted-foreground"
              title={t(`state.${s.state}`)}
            >
              {t(`state.${s.state}`)}
            </span>
            {s.action ? (
              <Button
                size="xs"
                variant="outline"
                disabled={s.action.disabled}
                onClick={s.action.run}
              >
                {s.action.label}
              </Button>
            ) : null}
          </li>
        ))}
      </ol>
      {rows.length ? (
        <ul
          aria-label={t('domains')}
          className="max-h-24 divide-y divide-border overflow-y-auto text-xs"
        >
          {rows.map((r) => (
            <li
              key={r.domain}
              className="flex flex-wrap items-center gap-2 py-0.5"
            >
              <span className="font-medium break-all">{r.domain}</span>
              {r.q?.isFetching ? (
                <Badge variant="muted">{t('dns.checking')}</Badge>
              ) : r.state === 'ok' ? (
                <Badge variant="success">{t('dns.ok')}</Badge>
              ) : r.state === 'bad' ? (
                <Badge variant="warning">
                  {t('dns.problems', { total: r.failing?.length ?? 0 })}
                </Badge>
              ) : (
                <Badge variant="muted">{t('dns.unknown')}</Badge>
              )}
              <span className="min-w-0 flex-1 text-muted-foreground">
                {r.failing?.map((it) => it.id.toUpperCase()).join(', ')}
              </span>
              <Button
                size="xs"
                variant="ghost"
                disabled={!r.q?.data}
                aria-label={t('dns.openFor', { domain: r.domain })}
                onClick={() => r.q?.data && onDomain(r.q.data)}
              >
                {t('dns.open')}
              </Button>
              <Button
                size="xs"
                variant="ghost"
                disabled={r.q?.isFetching}
                aria-label={t('dns.recheckFor', { domain: r.domain })}
                onClick={() => void r.q?.refetch()}
              >
                {t('dns.recheck')}
              </Button>
            </li>
          ))}
          {names.length > shown.length ? (
            <li className="py-1.5 text-muted-foreground">
              {t('dns.more', { total: names.length - shown.length })}
            </li>
          ) : null}
        </ul>
      ) : null}
    </section>
  )
}

function SendTest({ onSettings }: { onSettings: () => void }) {
  const { t } = useTranslation('mailDaily')
  const isRoot = useIsRoot()
  const state = useSystemEmail(isRoot).data
  const invalidate = useInvalidateMail()
  const [to, setTo] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const errorText = useErrorText()
  const onError = useCallback(
    (e: unknown) => setError(errorText(e).message),
    [errorText],
  )
  const gate = useStepUpGate(onError)
  const address = to.trim()
  const invalid = address !== '' && !EMAIL.test(address)

  if (!isRoot) {
    return (
      <span className="text-xs text-muted-foreground">
        {t('test.needsRoot')}
      </span>
    )
  }
  if (!state?.enabled) {
    return (
      <Button size="sm" variant="outline" onClick={onSettings}>
        {t('test.setUp')}
      </Button>
    )
  }
  const submit = async (e: FormEvent) => {
    e.preventDefault()
    setError(null)
    setBusy(true)
    await gate.guard(systemEmailStepUp, async () => {
      await systemEmailAction('test', address)
      void invalidate()
    })
    setBusy(false)
  }
  const last = state.last_test
  return (
    <form
      onSubmit={(e) => void submit(e)}
      className="flex min-w-0 flex-col items-end gap-1"
    >
      <div className="flex flex-wrap items-center gap-2">
        <Input
          type="email"
          className="h-8 w-56"
          aria-label={t('test.to')}
          aria-invalid={invalid}
          placeholder={t('test.placeholder')}
          value={to}
          onChange={(e) => setTo(e.target.value)}
        />
        <Reason why={invalid ? t('test.invalid') : undefined}>
          <Button
            type="submit"
            size="sm"
            className="gap-1"
            disabled={invalid || busy}
          >
            <SendGlassIcon size="1.1em" />
            {t('test.send')}
          </Button>
        </Reason>
      </div>
      {invalid ? (
        <p className="text-xs text-tone-danger">{t('test.invalid')}</p>
      ) : error ? (
        <p role="alert" className="text-xs text-tone-danger">
          {error}
        </p>
      ) : last ? (
        <p
          className={cn(
            'text-xs',
            last.ok ? 'text-muted-foreground' : 'text-tone-danger',
          )}
        >
          {t(last.ok ? 'test.lastOk' : 'test.lastFail', {
            to: last.to,
            message: last.message,
          })}
        </p>
      ) : null}
      <StepUpDialog
        scope={gate.pending?.scope ?? null}
        onVerified={() => {
          void gate.onVerified()
        }}
        onCancel={gate.cancel}
      />
    </form>
  )
}

// ref: e12584cae329
