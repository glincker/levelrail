import { lazy, Suspense, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { CopyButton } from '@/components/ui/copy-button'
import { StatusPill } from '@/components/kit'
import { formatDateTime } from '@/lib/formatDate'
import { useCanWriteSensitive } from '../../hooks/useCanWriteSensitive'
import { useMailCert, type MailCertRenewalState } from '../../queries/mailCert'
import { ClipReveal } from '@/components/ui/ClipReveal'

const MailCertRenewal = lazy(() => import('./MailCertRenewal'))

const sources = new Set(['self-signed', 'provided', 'uploaded', 'automatic'])

/** MailCertCard shows the certificate the mail ports serve and how it is renewed. */
export function MailCertCard({ installed }: { installed: boolean }) {
  const { t } = useTranslation('mailServer')
  const { t: tr } = useTranslation('mailCertRenewal')
  const canWrite = useCanWriteSensitive()
  const [open, setOpen] = useState(false)
  const cert = useMailCert(installed)
  const data = cert.data
  if (!installed || !data) return null

  const tone = !data.served || data.self_signed || data.days_left < 15
  const rows: [string, string | undefined][] = [
    [t('cert.host'), data.hostname],
    [
      t('cert.source'),
      sources.has(data.source) ? tr(`source.${data.source}`) : data.source,
    ],
    [t('cert.issuer'), data.issuer],
    [t('cert.expires'), data.not_after],
    [t('cert.serial'), data.serial],
    [t('cert.fingerprint'), data.sha256],
  ]

  return (
    <section
      aria-label={t('cert.title')}
      className="rounded-lg border border-border bg-card p-3"
    >
      <div className="mb-2 flex flex-wrap items-center justify-between gap-2">
        <h2 className="text-sm font-medium">{t('cert.title')}</h2>
        <span className="flex items-center gap-2">
          {data.served ? (
            <StatusPill
              tone={tone ? 'warning' : 'success'}
              label={
                data.self_signed
                  ? t('cert.selfSigned')
                  : t('cert.daysLeft', { count: data.days_left })
              }
              size="sm"
            />
          ) : null}
          {canWrite && data.renewal?.supported ? (
            <Button size="sm" variant="outline" onClick={() => setOpen(true)}>
              {data.renewal.auto_renew
                ? tr('action.manage')
                : tr('action.start')}
            </Button>
          ) : null}
        </span>
      </div>
      {data.served ? (
        <dl
          aria-label={t('cert.listLabel')}
          className="grid grid-cols-[auto_1fr] gap-x-3 gap-y-1 text-xs"
        >
          {rows
            .filter(([, v]) => v)
            .map(([k, v]) => (
              <div key={k} className="contents">
                <dt className="text-muted-foreground">{k}</dt>
                <dd className="truncate font-mono">
                  <ClipReveal text={v} />
                  {v}
                </dd>
              </div>
            ))}
        </dl>
      ) : (
        <p className="text-sm text-muted-foreground">{t('cert.notServed')}</p>
      )}
      {data.probe_error ? (
        <p className="mt-1 text-xs text-destructive">
          {t('cert.probeError', { message: data.probe_error })}
        </p>
      ) : null}
      {data.renewal?.supported ? <RenewalLine state={data.renewal} /> : null}
      {data.next_step && !data.renewal?.failure_code ? (
        <p className="mt-1 text-xs text-muted-foreground">{data.next_step}</p>
      ) : null}
      {open ? (
        <Suspense fallback={null}>
          <MailCertRenewal cert={data} onClose={() => setOpen(false)} />
        </Suspense>
      ) : null}
    </section>
  )
}

function RenewalLine({ state }: { state: MailCertRenewalState }) {
  const { t } = useTranslation('mailCertRenewal')
  return (
    <div className="mt-1 space-y-1 text-xs">
      <p className="text-muted-foreground">
        {state.auto_renew ? t('state.on') : t('state.off')}
        {state.next_renewal_at
          ? `. ${t('state.next', { date: formatDateTime(state.next_renewal_at) })}`
          : ''}
      </p>
      {state.phase === 'scheduled' ? (
        <p>{t('state.waiting', { date: formatDateTime(state.next_try_at) })}</p>
      ) : null}
      {state.failure_code ? (
        <p role="alert" className="break-words text-tone-danger">
          {t(`fail.${state.failure_code}`)} {state.failure_detail}{' '}
          {state.auto_renew && state.next_try_at
            ? t('state.nextTry', { date: formatDateTime(state.next_try_at) })
            : ''}
        </p>
      ) : null}
      <MailCertLeftOn state={state} />
    </div>
  )
}

/** Names what a run switched on and what stays, with the way to remove it. */
export function MailCertLeftOn({ state }: { state: MailCertRenewalState }) {
  const { t } = useTranslation('mailCertRenewal')
  if (!state.left_on?.length) return null
  return (
    <ul className="space-y-1 text-muted-foreground">
      {state.left_on.map((l) => (
        <li key={l.code} className="break-words">
          {t(`left.${l.code}`, { host: l.name })}{' '}
          <code className="break-all font-mono">{l.command}</code>{' '}
          <CopyButton value={l.command} />
        </li>
      ))}
    </ul>
  )
}
