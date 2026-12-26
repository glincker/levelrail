import type { RefObject } from 'react'
import { useTranslation } from 'react-i18next'
import { CircleCheckGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import type { CreateInviteResponse } from '@/queries/invites'
import { InviteLinkPanel } from './InviteLinkPanel'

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
  return (
    <ModalShell
      open={open}
      onOpenChange={onOpenChange}
      size="sm"
      keepOpenOnOutsidePress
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
      <InviteLinkPanel invite={invite} onLeave={() => onOpenChange(false)} />
      <ModalFooter>
        <Button
          type="button"
          variant="outline"
          size="sm"
          onClick={() => onOpenChange(false)}
        >
          {t('invite.created.done')}
        </Button>
      </ModalFooter>
    </ModalShell>
  )
}
