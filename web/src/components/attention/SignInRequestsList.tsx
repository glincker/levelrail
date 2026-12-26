import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { InboxGlassIcon } from '@thesvg/ui-react'
import { EmptyState } from '@/components/ui/empty-state'
import { SignInRequestCard } from '../signin/SignInRequestCard'
import type {
  SignInApprovalRequest,
  SignInCodeRequest,
} from '../../queries/signIn'
import { SignInCodeRow } from './SignInCodeRow'

export function SignInRequestsList({
  codes,
  approvals,
}: {
  codes: SignInCodeRequest[]
  approvals: SignInApprovalRequest[]
}) {
  const { t } = useTranslation('signIn', { useSuspense: false })
  // Decided requests leave the server list; keep them so the result stays visible.
  const [seen, setSeen] = useState<Record<string, SignInApprovalRequest>>({})
  if (approvals.some((a) => seen[a.id] === undefined)) {
    setSeen((s) => ({
      ...s,
      ...Object.fromEntries(approvals.map((a) => [a.id, a])),
    }))
  }
  const live = new Set(approvals.map((a) => a.id))
  const shown = [
    ...approvals,
    ...Object.values(seen).filter((a) => !live.has(a.id)),
  ]
  if (codes.length === 0 && shown.length === 0) {
    return (
      <EmptyState
        compact
        icon={<InboxGlassIcon className="size-5" />}
        title={t('requests.empty')}
      />
    )
  }
  return (
    <ul className="space-y-3">
      {codes.map((c) => (
        <SignInCodeRow key={c.id} request={c} />
      ))}
      {shown.map((a) => (
        <li key={a.id}>
          <SignInRequestCard request={a} gone={!live.has(a.id)} />
        </li>
      ))}
    </ul>
  )
}
