import { useTranslation } from 'react-i18next'
import { ShieldCheckGlassIcon } from '@thesvg/ui-react'
import { ModalShell } from '@/components/ui/modal-shell'
import type { SignInApprovalRequest } from '../../queries/signIn'
import { SignInRequestCard } from './SignInRequestCard'

/** Reviews one waiting sign-in. Closing it decides nothing. */
export function SignInReviewModal({
  request,
  gone,
  open,
  onClose,
}: {
  request: SignInApprovalRequest
  /** The server no longer lists it: decided here or elsewhere, or expired. */
  gone: boolean
  open: boolean
  onClose: () => void
}) {
  const { t } = useTranslation('signIn', { useSuspense: false })
  return (
    <ModalShell
      open={open}
      onOpenChange={(next) => {
        if (!next) onClose()
      }}
      keepOpenOnOutsidePress
      size="md"
      logo={
        <ShieldCheckGlassIcon
          aria-hidden="true"
          className="size-6 text-tone-warning"
        />
      }
      title={t('request.headline')}
      subtitle={t('request.risk')}
      focusBody
    >
      <SignInRequestCard
        request={request}
        gone={gone}
        inModal
        onDone={onClose}
      />
    </ModalShell>
  )
}

// ref: 0642f21e289b
