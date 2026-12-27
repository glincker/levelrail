import { copyText } from '@/lib/clipboard'
import { useState } from 'react'
import {
  CopyGlassIcon,
  EllipsisGlassIcon,
  MailGlassIcon,
  RestoreGlassIcon,
  TrashGlassIcon,
} from '@thesvg/ui-react'
import { DataListRow } from '@/components/ui/data-list-row'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { RevokeInviteDialog } from './RevokeInviteDialog'
import { InviteCreatedModal } from './invite/InviteCreatedModal'
import { useReplaceInvite, useRevokeInvite } from '../queries/invites'
import type { CreateInviteResponse, InviteResource } from '../queries/invites'
import { formatDate } from '@/lib/formatDate'
import { ListFilterInput } from './ListFilterInput'
import { useListFilter } from './useListFilter'

// InvitesTable renders the Users settings page's pending-invites list.
// links maps invite ID to its plaintext accept link, known only for
// invites created earlier in this same page session (InviteMemberDialog's
// onSuccess populates it): the server only ever stores a token's hash
// (store.Invite.TokenHash, matching api_tokens' own convention), so a row
// loaded fresh from GET /api/v1/invites has no plaintext link to offer,
// the same "shown once" constraint CreateTokenDialog's own plaintext
// token has. That row's action cell explains this instead of pretending
// a link is available.
//
// isRoot/ownUserID decide whether the Revoke button renders per row,
// mirroring handleRevokeInvite's own server-side rule (invites.go): root
// can revoke any invite, anyone else only the ones they created
// themselves. The list itself is already scoped that way by
// GET /api/v1/invites for a non-root caller, so in practice every row a
// non-root session sees is already its own, but the per-row check stays
// explicit rather than assumed.
export function InvitesTable({
  invites,
  links,
  isRoot,
  ownUserID,
}: {
  invites: InviteResource[]
  links: Record<string, string>
  isRoot: boolean
  ownUserID?: string
}) {
  const { t } = useTranslation('settings')
  // Held here, not in the row: revoking unmounts the old row.
  const replace = useReplaceInvite()
  const [created, setCreated] = useState<CreateInviteResponse | null>(null)
  const [newLinks, setNewLinks] = useState<Record<string, string>>({})
  const { t: ta } = useTranslation('access')
  const revoke = useRevokeInvite()
  const [clearing, setClearing] = useState(false)
  const expired = invites.filter(
    (inv) => inv.expired && (isRoot || inv.created_by === ownUserID),
  )
  const list = useListFilter(invites, (inv) => `${inv.email} ${inv.role}`)

  async function clearExpired() {
    setClearing(true)
    try {
      for (const inv of expired) await revoke.mutateAsync(inv.id)
    } catch {
      // The mutation's own error state renders below.
    } finally {
      setClearing(false)
    }
  }

  function newLink(invite: InviteResource) {
    replace.mutate(invite, {
      onSuccess: (next) => {
        setNewLinks((prev) => ({ ...prev, [next.id]: next.link }))
        setCreated(next)
      },
    })
  }

  const feedback = (
    <>
      {replace.isError ? (
        <Alert variant="destructive">
          <AlertDescription>
            {t(
              replace.error.revoked
                ? 'usersPage.invites.newLinkRevoked'
                : 'usersPage.invites.newLinkFailed',
              {
                email: replace.variables.email,
                error: replace.error.message,
              },
            )}
          </AlertDescription>
        </Alert>
      ) : null}
      {created ? (
        <InviteCreatedModal
          open
          onOpenChange={(open) => {
            if (!open) setCreated(null)
          }}
          invite={created}
        />
      ) : null}
    </>
  )

  if (invites.length === 0) {
    return (
      <>
        {feedback}
        <div className="flex items-center gap-3 py-4">
          <div className="flex size-8 shrink-0 items-center justify-center rounded-full bg-muted text-muted-foreground">
            <MailGlassIcon className="size-5" />
          </div>
          <div className="space-y-0.5">
            <p className="text-sm font-medium text-foreground">
              {t('usersPage.invites.empty')}
            </p>
            <p className="text-sm text-muted-foreground">
              {t('usersPage.invites.emptyBody')}
            </p>
          </div>
        </div>
      </>
    )
  }

  return (
    <>
      {feedback}
      {revoke.isError ? (
        <Alert variant="destructive">
          <AlertDescription>{revoke.error.message}</AlertDescription>
        </Alert>
      ) : null}
      {expired.length > 0 ? (
        <div className="flex justify-end">
          <Button
            type="button"
            variant="outline"
            size="sm"
            disabled={clearing}
            onClick={() => {
              void clearExpired()
            }}
          >
            <TrashGlassIcon size="1.4em" aria-hidden="true" />
            {ta('invitesExpired.remove', { count: expired.length })}
          </Button>
        </div>
      ) : null}
      {list.filterable ? (
        <ListFilterInput
          value={list.query}
          onChange={list.setQuery}
          matched={list.shown.length}
        />
      ) : null}
      <ul aria-label={t('tables.invites')}>
        {list.shown.map((invite) => (
          <InviteRow
            key={invite.id}
            invite={invite}
            link={links[invite.id] ?? newLinks[invite.id]}
            canRevoke={isRoot || invite.created_by === ownUserID}
            replacing={replace.isPending}
            onNewLink={newLink}
          />
        ))}
      </ul>
    </>
  )
}

function InviteRow({
  invite,
  link,
  canRevoke,
  replacing,
  onNewLink,
}: {
  invite: InviteResource
  link?: string
  canRevoke: boolean
  replacing: boolean
  onNewLink: (invite: InviteResource) => void
}) {
  const { t } = useTranslation('settings')
  const [revokeOpen, setRevokeOpen] = useState(false)

  function copyLink(value: string) {
    void copyText(value, undefined, { title: t('usersPage.invites.copied') })
  }

  return (
    <>
      <DataListRow
        wrapStatus
        className={invite.expired ? 'opacity-60' : undefined}
        leading={<MailGlassIcon className="size-5" />}
        title={invite.email}
        subtitle={t('usersPage.invites.dates', {
          sent: formatDate(new Date(invite.created_at)),
          expires: formatDate(new Date(invite.expires_at)),
        })}
        status={
          <div className="flex flex-wrap items-center gap-1 sm:justify-end">
            <Badge variant="outline">
              {invite.role ?? t('usersPage.table.custom')}
            </Badge>
            <Badge variant={invite.expired ? 'destructive' : 'muted'}>
              {invite.expired
                ? t('usersPage.invites.expired')
                : t('usersPage.invites.pending')}
            </Badge>
          </div>
        }
        menu={
          <DropdownMenu>
            <DropdownMenuTrigger
              render={
                <Button
                  type="button"
                  variant="ghost"
                  size="icon-sm"
                  aria-label={t('usersPage.table.rowActions', {
                    email: invite.email,
                  })}
                />
              }
            >
              <EllipsisGlassIcon size="1.4em" />
            </DropdownMenuTrigger>
            <DropdownMenuContent align="end">
              <DropdownMenuItem
                disabled={!link}
                onClick={() => {
                  if (link) copyLink(link)
                }}
              >
                <CopyGlassIcon size="1.4em" />
                {t('usersPage.invites.copyLink')}
              </DropdownMenuItem>
              {!link ? (
                <p className="max-w-56 px-2 py-1 text-xs text-muted-foreground">
                  {t('usersPage.invites.linkGone')}
                </p>
              ) : null}
              {canRevoke ? (
                <DropdownMenuItem
                  disabled={replacing}
                  onClick={() => {
                    onNewLink(invite)
                  }}
                >
                  <RestoreGlassIcon size="1.4em" />
                  {t('usersPage.invites.newLink')}
                </DropdownMenuItem>
              ) : null}
              {canRevoke ? (
                <DropdownMenuItem
                  className="text-destructive"
                  onClick={() => {
                    setRevokeOpen(true)
                  }}
                >
                  <TrashGlassIcon size="1.4em" />
                  {t('usersPage.invites.revoke')}
                </DropdownMenuItem>
              ) : null}
            </DropdownMenuContent>
          </DropdownMenu>
        }
      />
      {canRevoke ? (
        <RevokeInviteDialog
          invite={invite}
          controlled={{ open: revokeOpen, onOpenChange: setRevokeOpen }}
        />
      ) : null}
    </>
  )
}
