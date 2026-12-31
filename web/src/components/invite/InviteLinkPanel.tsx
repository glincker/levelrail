import { useTranslation } from 'react-i18next'
import { Link } from '@tanstack/react-router'
import {
  CircleCheckGlassIcon,
  MailGlassIcon,
  QrCodeGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import { Button, buttonVariants } from '@/components/ui/button'
import { CopyButton } from '@/components/ui/copy-button'
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from '@/components/ui/popover'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { ApiError } from '@/lib/apiError'
import { formatAbsoluteTime, formatRelativeTime } from '@/lib/relativeTime'
import { isPrivateHost, urlHost } from '@/lib/urlReachability'
import { useEmailStatus } from '@/queries/emailSettings'
import { useInviteDelivery } from '@/queries/inviteDelivery'
import type { CreateInviteResponse, InviteResource } from '@/queries/invites'
import { serverUrl, useServerBase } from '../../lib/serverAddress'
import { QrCode } from '../security/QrCode'

/** What the server did when the invite was made: tried to email it, had no email set up, or nobody here saw it. */
export type InviteMail = 'now' | 'none' | 'unknown'

// Adds the names a browser resolves only inside one network (bare hostnames, .lan, CGNAT overlays).
function isLocalOnly(host: string): boolean {
  if (isPrivateHost(host)) return true
  if (!host.includes('.') && !host.includes(':')) return true
  if (/\.(lan|internal|home\.arpa)$/i.test(host)) return true
  return /^100\.(6[4-9]|[7-9]\d|1[01]\d|12[0-7])\./.test(host)
}

type MailKey =
  | 'checking'
  | 'unknown'
  | 'notConfigured'
  | 'notSent'
  | 'noRecord'
  | 'noAccess'
  | 'queued'
  | 'sent'
  | 'failed'

/** Only the email log may say "sent"; everything short of that is named as what it is. */
function useMailKey(
  invite: InviteResource & { email_queued?: boolean },
  sent: InviteMail,
): MailKey {
  // The server's own answer outranks what this account can read about email settings.
  const mail = sent === 'now' && invite.email_queued === false ? 'none' : sent
  const status = useEmailStatus()
  const configured = status.data?.configured === true
  const delivery = useInviteDelivery(
    invite.email,
    invite.created_at,
    mail === 'unknown' || (mail === 'now' && configured),
  )
  if (delivery.data) return delivery.data.status === 'sent' ? 'sent' : 'failed'
  if (mail === 'none') return configured ? 'notSent' : 'notConfigured'
  if (delivery.isError)
    return delivery.error instanceof ApiError && delivery.error.status === 403
      ? 'noAccess'
      : 'unknown'
  if (mail === 'unknown') return delivery.isPending ? 'checking' : 'noRecord'
  if (invite.email_queued) return 'queued'
  if (status.isError) return 'unknown'
  if (!status.data) return 'checking'
  return configured ? 'queued' : 'notConfigured'
}

const ACTION = 'underline underline-offset-2'

/** InviteMailState says whether the invite was emailed, with the way to fix it when it was not. */
export function InviteMailState({
  invite,
  mail,
  onSetUpEmail,
}: {
  invite: InviteResource
  mail: InviteMail
  /** Opens email setup in place; without it the settings page is linked. */
  onSetUpEmail?: () => void
}) {
  const { t } = useTranslation('connectSetup')
  const key = useMailKey(invite, mail)
  const Icon =
    key === 'sent'
      ? CircleCheckGlassIcon
      : key === 'failed' || key === 'notConfigured'
        ? TriangleAlertGlassIcon
        : MailGlassIcon
  const tone =
    key === 'sent'
      ? 'text-tone-success'
      : key === 'failed' || key === 'notConfigured'
        ? 'text-tone-warning'
        : 'text-muted-foreground'
  return (
    <p role="status" className="flex items-start gap-2 text-sm">
      <Icon
        className={`mt-0.5 shrink-0 ${tone}`}
        size="1.2em"
        aria-hidden="true"
      />
      <span>
        {t(`invite.created.mail.${key}`, { email: invite.email })}{' '}
        {key === 'notConfigured' ? (
          onSetUpEmail ? (
            <button type="button" className={ACTION} onClick={onSetUpEmail}>
              {t('invite.created.mail.setup')}
            </button>
          ) : (
            <Link to="/settings/email" className={ACTION}>
              {t('invite.created.mail.setup')}
            </Link>
          )
        ) : key === 'failed' ? (
          <Link to="/settings/email-log" className={ACTION}>
            {t('invite.created.mail.log')}
          </Link>
        ) : null}
      </span>
    </p>
  )
}

/** InviteLinkPanel is what there is to do with a fresh invite: copy, scan, share, and see whether it was emailed. */
export function InviteLinkPanel({
  invite,
  mail = 'now',
  onSetUpEmail,
  onLeave,
}: {
  invite: CreateInviteResponse
  mail?: InviteMail
  onSetUpEmail?: () => void
  /** Called when a link in the panel opens another page. */
  onLeave?: () => void
}) {
  const { t } = useTranslation('connectSetup')
  const { base } = useServerBase()
  const mails = useEmailStatus().data?.configured === true
  // An older server can answer with a bare path, which is useless once pasted elsewhere.
  const link = new URL(serverUrl(base, invite.link))
  const href = link.href
  const host = urlHost(href) ?? ''
  const localOnly = isLocalOnly(host)
  const plainHttp = link.protocol === 'http:'
  const shareText = t('invite.created.shareText')
  const mailto = `mailto:${encodeURIComponent(invite.email)}?subject=${encodeURIComponent(
    t('invite.created.shareSubject'),
  )}&body=${encodeURIComponent(`${shareText}\n\n${href}`)}`
  const canShare = typeof navigator.share === 'function'

  return (
    <div className="space-y-3">
      <div className="flex items-center gap-2 rounded-lg border border-input bg-muted/50 py-1.5 pr-1.5 pl-3">
        <TruncatedText
          as="code"
          text={href}
          className="flex-1 font-mono text-xs"
        />
        <Popover>
          <PopoverTrigger
            render={
              <Button
                type="button"
                variant="ghost"
                size="icon-sm"
                aria-label={t('invite.created.qr')}
                title={t('invite.created.qr')}
              />
            }
          >
            <QrCodeGlassIcon className="size-5" aria-hidden="true" />
          </PopoverTrigger>
          <PopoverContent align="end" className="w-60 text-center">
            <QrCode
              value={href}
              label={t('invite.created.qrLabel', { email: invite.email })}
            />
            <p>{t('invite.created.qrHint')}</p>
          </PopoverContent>
        </Popover>
        <CopyButton value={href} variant="default">
          {t('invite.created.copy')}
        </CopyButton>
      </div>
      <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
        {/* The server sends it once email is set up; until then the person's own mail app can. */}
        {mails ? null : (
          <a
            href={mailto}
            className={buttonVariants({ variant: 'ghost', size: 'sm' })}
          >
            {t('invite.created.email')}
          </a>
        )}
        {canShare ? (
          <Button
            type="button"
            variant="ghost"
            size="sm"
            onClick={() => {
              // Dismissing the share sheet rejects, which is not an error.
              navigator
                .share({ title: shareText, url: href })
                .catch(() => undefined)
            }}
          >
            {t('invite.created.share')}
          </Button>
        ) : null}
        {/* Plain text: a tooltip here would cover the link above. */}
        <time
          dateTime={invite.expires_at}
          className="ml-auto text-sm text-muted-foreground"
        >
          {t('invite.created.expires', {
            when: formatRelativeTime(invite.expires_at),
          })}{' '}
          ({formatAbsoluteTime(invite.expires_at)})
        </time>
      </div>
      <InviteMailState
        invite={invite}
        mail={mail}
        onSetUpEmail={onSetUpEmail}
      />
      {localOnly || plainHttp ? (
        <div
          role="note"
          className="flex items-start gap-2 text-sm text-muted-foreground"
        >
          <TriangleAlertGlassIcon
            className="mt-0.5 shrink-0 text-tone-warning"
            size="1.2em"
            aria-hidden="true"
          />
          <p>
            {localOnly ? `${t('invite.created.localOnly', { host })} ` : null}
            {plainHttp ? `${t('invite.created.plainHttp')} ` : null}
            <Link to="/domains" className={ACTION} onClick={onLeave}>
              {t('invite.created.setDomain')}
            </Link>
          </p>
        </div>
      ) : null}
    </div>
  )
}

// ref: 62a6f3a4a2f9
