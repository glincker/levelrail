import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ChevronDownGlassIcon, MailGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { CopyButton } from '@/components/ui/copy-button'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { cn } from '@/lib/utils'
import { useEmailStatus } from '@/queries/emailSettings'
import type { InviteResource } from '@/queries/invites'
import {
  InviteLinkPanel,
  InviteMailState,
  type InviteMail,
} from './InviteLinkPanel'

/** InviteResultCard is one invite in place: a compact row that opens to its link, mail state and actions. */
export function InviteResultCard({
  invite,
  link,
  mail,
  open,
  onOpenChange,
  busy,
  onReplace,
  onRevoke,
  onSetUpEmail,
}: {
  invite: InviteResource
  /** Known only to whoever created the invite; the server never shows it again. */
  link?: string
  mail: InviteMail
  open: boolean
  onOpenChange: (open: boolean) => void
  /** A resend or revoke is running. */
  busy: boolean
  /** Makes a new link, which the server also emails when it can. */
  onReplace: () => void
  onRevoke: () => void
  onSetUpEmail?: () => void
}) {
  const { t } = useTranslation(['connectSetup', 'settings'])
  const configured = useEmailStatus().data?.configured === true
  const [confirming, setConfirming] = useState(false)
  const bodyId = useId()
  const { email } = invite
  const replaceLabel = !configured
    ? t('settings:usersPage.invites.newLink')
    : mail === 'none'
      ? t('invite.row.sendNow')
      : t('invite.row.sendAgain')

  return (
    <div className="min-w-0 rounded-2xl bg-foreground/4 px-4 py-2">
      <div className="flex min-h-9 min-w-0 items-center gap-2">
        <MailGlassIcon
          aria-hidden="true"
          className="size-5 shrink-0 text-brand"
        />
        <TruncatedText text={email} className="flex-1 text-base font-medium" />
        {invite.role ? <Badge variant="muted">{invite.role}</Badge> : null}
        {invite.expired ? (
          <Badge variant="destructive">
            {t('settings:usersPage.invites.expired')}
          </Badge>
        ) : null}
        {link && !open ? (
          <CopyButton
            value={link}
            variant="ghost"
            aria-label={t('invite.row.copy', { email })}
          />
        ) : null}
        <Button
          type="button"
          variant="ghost"
          size="icon-sm"
          aria-expanded={open}
          aria-controls={open ? bodyId : undefined}
          aria-label={t('invite.row.details', { email })}
          onClick={() => onOpenChange(!open)}
        >
          <ChevronDownGlassIcon
            aria-hidden="true"
            className={cn(
              'transition-transform motion-reduce:transition-none',
              open && 'rotate-180',
            )}
          />
        </Button>
      </div>
      {open ? (
        <div id={bodyId} className="space-y-3 pt-2 pb-1.5">
          {link ? (
            <InviteLinkPanel
              invite={{ ...invite, link }}
              mail={mail}
              onSetUpEmail={onSetUpEmail}
            />
          ) : (
            <>
              <InviteMailState
                invite={invite}
                mail={mail}
                onSetUpEmail={onSetUpEmail}
              />
              <p className="text-sm text-muted-foreground">
                {t('invite.row.linkGone')}
              </p>
            </>
          )}
          <div className="flex flex-wrap items-center gap-2">
            <Button
              type="button"
              variant="outline"
              size="sm"
              disabled={busy}
              onClick={onReplace}
            >
              {replaceLabel}
            </Button>
            {/* One button for both presses, so focus never leaves it. */}
            <Button
              type="button"
              variant={confirming ? 'destructive' : 'ghost'}
              size="sm"
              disabled={busy}
              onBlur={() => setConfirming(false)}
              onClick={() => {
                if (confirming) onRevoke()
                setConfirming(!confirming)
              }}
            >
              {confirming
                ? t('invite.row.revokeConfirm')
                : t('settings:usersPage.invites.revoke')}
            </Button>
            <span className="text-sm text-muted-foreground">
              {t('invite.row.replaces')}
            </span>
          </div>
        </div>
      ) : null}
    </div>
  )
}

// ref: 230004c3e642
