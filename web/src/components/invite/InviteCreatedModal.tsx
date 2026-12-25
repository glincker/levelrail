import { useState, type RefObject } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from '@tanstack/react-router'
import {
  CircleCheckGlassIcon,
  MailGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button, buttonVariants } from '@/components/ui/button'
import { CopyButton } from '@/components/ui/copy-button'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/tooltip'
import { formatAbsoluteTime, formatRelativeTime } from '@/lib/relativeTime'
import { isPrivateHost, urlHost } from '@/lib/urlReachability'
import { useEmailStatus } from '@/queries/emailSettings'
import { useInviteDelivery } from '@/queries/inviteDelivery'
import type { CreateInviteResponse } from '@/queries/invites'
import { serverUrl, useServerBase } from '../../lib/serverAddress'

// Adds the names a browser resolves only inside one network (bare hostnames, .lan, CGNAT overlays).
function isLocalOnly(host: string): boolean {
  if (isPrivateHost(host)) return true
  if (!host.includes('.') && !host.includes(':')) return true
  if (/\.(lan|internal|home\.arpa)$/i.test(host)) return true
  return /^100\.(6[4-9]|[7-9]\d|1[01]\d|12[0-7])\./.test(host)
}

function EmailState({ invite }: { invite: CreateInviteResponse }) {
  const { t } = useTranslation('connectSetup')
  const status = useEmailStatus()
  const configured = status.data?.configured === true
  const delivery = useInviteDelivery(
    invite.email,
    invite.created_at,
    configured,
  )

  let key = 'invite.created.mail.checking'
  let to: '/settings/email' | '/settings/email-log' | null = null
  let warn = false
  if (status.isError) {
    key = 'invite.created.mail.unknown'
  } else if (status.data && !configured) {
    key = 'invite.created.mail.notConfigured'
    to = '/settings/email'
    warn = true
  } else if (configured) {
    const result = delivery.data?.status
    if (result === 'sent') key = 'invite.created.mail.sent'
    else if (result) {
      key = 'invite.created.mail.failed'
      to = '/settings/email-log'
      warn = true
    } else key = 'invite.created.mail.queued'
  }

  return (
    <p role="status" className="flex items-start gap-2">
      {warn ? (
        <TriangleAlertGlassIcon
          className="mt-0.5 shrink-0 text-tone-warning"
          size="1.2em"
          aria-hidden="true"
        />
      ) : (
        <MailGlassIcon
          className="mt-0.5 shrink-0 text-muted-foreground"
          size="1.2em"
          aria-hidden="true"
        />
      )}
      <span>
        {t(key as 'invite.created.mail.sent', { email: invite.email })}
        {to ? (
          <>
            {' '}
            <Link to={to} className="underline underline-offset-2">
              {to === '/settings/email'
                ? t('invite.created.mail.setup')
                : t('invite.created.mail.log')}
            </Link>
          </>
        ) : null}
      </span>
    </p>
  )
}

export function InviteCreatedModal({
  open,
  onOpenChange,
  invite,
  finalFocus,
}: Readonly<{
  open: boolean
  onOpenChange: (open: boolean) => void
  invite: CreateInviteResponse
  finalFocus?: RefObject<HTMLElement | null>
}>) {
  const { t } = useTranslation('connectSetup')
  const [full, setFull] = useState(false)
  const { base } = useServerBase()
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
  const exact = formatAbsoluteTime(invite.expires_at)

  return (
    <ModalShell
      open={open}
      onOpenChange={onOpenChange}
      size="sm"
      finalFocus={finalFocus}
      logo={
        <CircleCheckGlassIcon
          className="size-6 text-tone-success"
          aria-hidden="true"
        />
      }
      title={t('invite.created.title')}
      subtitle={
        <span className="flex flex-wrap items-center gap-2">
          <span className="break-all">{invite.email}</span>
          {invite.role ? <Badge variant="outline">{invite.role}</Badge> : null}
        </span>
      }
    >
      <div className="space-y-3">
        <div className="rounded-lg border border-input bg-muted/50 px-3 py-2">
          <div id="invite-link" className="min-w-0 font-mono text-xs">
            {full ? (
              <code className="block break-all">{href}</code>
            ) : (
              <TruncatedText as="code" text={href} />
            )}
          </div>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <Button
            type="button"
            variant="ghost"
            size="sm"
            aria-expanded={full}
            aria-controls="invite-link"
            onClick={() => setFull((v) => !v)}
          >
            {full ? t('invite.created.hideFull') : t('invite.created.showFull')}
          </Button>
          <a
            href={mailto}
            className={buttonVariants({ variant: 'ghost', size: 'sm' })}
          >
            {t('invite.created.email')}
          </a>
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
          <Tooltip>
            <TooltipTrigger
              render={<button type="button" />}
              className="ml-auto rounded-full"
              aria-label={t('invite.created.expiresExact', { date: exact })}
            >
              <Badge variant="muted">
                {t('invite.created.expires', {
                  when: formatRelativeTime(invite.expires_at),
                })}
              </Badge>
            </TooltipTrigger>
            <TooltipContent>{exact}</TooltipContent>
          </Tooltip>
        </div>
        <EmailState invite={invite} />
        {localOnly || plainHttp ? (
          <div
            role="note"
            className="flex items-start gap-2 text-muted-foreground"
          >
            <TriangleAlertGlassIcon
              className="mt-0.5 shrink-0 text-tone-warning"
              size="1.2em"
              aria-hidden="true"
            />
            <div className="space-y-1">
              {localOnly ? (
                <p>{t('invite.created.localOnly', { host })}</p>
              ) : null}
              {plainHttp ? <p>{t('invite.created.plainHttp')}</p> : null}
              <Link
                to="/domains"
                className="underline underline-offset-2"
                onClick={() => onOpenChange(false)}
              >
                {t('invite.created.setDomain')}
              </Link>
            </div>
          </div>
        ) : null}
      </div>
      <ModalFooter>
        <Button
          type="button"
          variant="outline"
          size="sm"
          onClick={() => onOpenChange(false)}
        >
          {t('invite.created.done')}
        </Button>
        <CopyButton value={href} variant="default">
          {t('invite.created.copy')}
        </CopyButton>
      </ModalFooter>
    </ModalShell>
  )
}
