import { lazy, Suspense, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useRouterState } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { ShieldCheckGlassIcon } from '@thesvg/ui-react'
import { ShellNotice } from '@/components/shell/banners/ShellNotice'
import { Button } from '@/components/ui/button'
import { ipScope } from '../../lib/signInRequest'
import {
  signInRequestsQueryOptions,
  type SignInApprovalRequest,
} from '../../queries/signIn'
import { deviceTitle } from '../signin/signInRequestHooks'
import { SignInCodeNotice } from './SignInCodeRow'

// The review code stays out of the first load: it only matters while a request is pending.
const SignInReviewModal = lazy(() =>
  import('../signin/SignInReviewModal').then((m) => ({
    default: m.SignInReviewModal,
  })),
)

// Pages whose content already is the sign-in card, so a notice would repeat it.
const OWN_CARD_PATHS = new Set(['/approve-sign-in', '/security'])

// Shown on every other page while someone is signing in to this account with a
// code or from a new browser. It never fetches a code until asked.
export function SignInRequestsBanner() {
  const { data } = useQuery(signInRequestsQueryOptions())
  const { t } = useTranslation('signIn', { useSuspense: false })
  const path = useRouterState({ select: (s) => s.location.pathname })
  // A copy, so the query dropping a decided request does not close its result.
  const [reviewing, setReviewing] = useState<SignInApprovalRequest | null>(null)
  const [open, setOpen] = useState(false)
  const own = OWN_CARD_PATHS.has(path)
  if (own && open) setOpen(false)
  if (own) return null
  const approvals = data?.approvals ?? []
  return (
    <>
      {approvals.map((a) => (
        <ShellNotice
          key={a.id}
          kind="signInApproval"
          instance={a.id}
          tone="warning"
          icon={<ShieldCheckGlassIcon />}
          text={t('request.row', {
            device: deviceTitle(a, t),
            where:
              ipScope(a.requester_ip) === 'this-computer'
                ? t('request.scope.this-computer')
                : a.requester_ip,
          })}
          action={
            <Button
              type="button"
              size="sm"
              className="shrink-0"
              onClick={() => {
                setReviewing(a)
                setOpen(true)
              }}
            >
              {t('request.review')}
            </Button>
          }
        />
      ))}
      {(data?.codes ?? []).map((c) => (
        <SignInCodeNotice key={c.id} request={c} />
      ))}
      {reviewing ? (
        <Suspense fallback={null}>
          <SignInReviewModal
            key={reviewing.id}
            request={reviewing}
            gone={!approvals.some((a) => a.id === reviewing.id)}
            open={open}
            onClose={() => {
              setOpen(false)
            }}
          />
        </Suspense>
      ) : null}
    </>
  )
}
