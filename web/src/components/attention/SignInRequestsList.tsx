import { EmptyState } from '@/components/ui/empty-state'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { KeyGlassIcon, InboxGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import { SignInRequestCard } from '../signin/SignInRequestCard'
import {
  revealLoginCode,
  type SignInApprovalRequest,
  type SignInCodeRequest,
} from '../../queries/signIn'
import { formatDateTime } from '@/lib/formatDate'
import { cn } from '@/lib/utils'

export function SignInRequestsList({
  codes,
  approvals,
  compact = false,
  onHold,
  onRelease,
}: {
  codes: SignInCodeRequest[]
  approvals: SignInApprovalRequest[]
  compact?: boolean
  onHold?: (id: string) => void
  onRelease?: (id: string) => void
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
  const [dismissed, setDismissed] = useState<ReadonlySet<string>>(new Set())
  const shown = [
    ...approvals,
    ...Object.values(seen).filter((a) => !live.has(a.id)),
  ].filter((a) => !dismissed.has(a.id))
  const dismiss = (id: string) => {
    setDismissed((s) => new Set(s).add(id))
    onRelease?.(id)
  }
  if (!compact && codes.length === 0 && shown.length === 0) {
    return (
      <EmptyState
        compact
        icon={<InboxGlassIcon className="size-5" />}
        title={t('requests.empty')}
      />
    )
  }
  return (
    <ul className={compact ? undefined : 'space-y-3'}>
      {codes.map((c) => (
        <CodeRow key={c.id} request={c} compact={compact} />
      ))}
      {shown.map((a) => (
        <li key={a.id}>
          <SignInRequestCard
            request={a}
            compact={compact}
            gone={!live.has(a.id)}
            onHold={onHold}
            onDone={dismiss}
          />
        </li>
      ))}
    </ul>
  )
}

function RequestContext({
  ip,
  agent,
  at,
}: {
  ip: string
  agent: string
  at: string
}) {
  const { t } = useTranslation('signIn', { useSuspense: false })
  return (
    <>
      <p className="text-xs text-muted-foreground">
        {t('requests.context', {
          ip,
          agent,
          time: formatDateTime(new Date(at)),
        })}
      </p>
      <p className="text-xs text-muted-foreground">{t('requests.warning')}</p>
    </>
  )
}

function CodeRow({
  request,
  compact,
}: {
  request: SignInCodeRequest
  compact: boolean
}) {
  const { t } = useTranslation('signIn', { useSuspense: false })
  const [code, setCode] = useState<string | null>(null)
  return (
    <li
      className={cn(
        'flex flex-wrap items-center gap-x-4 gap-y-2',
        compact && 'pt-3',
      )}
    >
      <KeyGlassIcon aria-hidden="true" className="size-6 shrink-0" />
      <div className="min-w-0 flex-1">
        <p className="font-medium">{t('requests.codeTitle')}</p>
        <RequestContext
          ip={request.requester_ip}
          agent={request.user_agent}
          at={request.created_at}
        />
      </div>
      {code ? (
        <span
          className="font-mono text-xl font-semibold tracking-widest"
          data-testid="sign-in-code"
        >
          {code}
        </span>
      ) : null}
      {request.revealable ? (
        <Button
          type="button"
          size="sm"
          variant="outline"
          onClick={() => {
            if (code) {
              setCode(null)
              return
            }
            revealLoginCode(request.id)
              .then((res) => setCode(res.code))
              .catch((err: unknown) => {
                toast.add({
                  title:
                    err instanceof Error
                      ? err.message
                      : t('requests.actionFailed'),
                  type: 'error',
                })
              })
          }}
        >
          {code ? t('requests.hide') : t('requests.show')}
        </Button>
      ) : (
        <p className="text-xs text-muted-foreground">
          {t('requests.notRevealable')}
        </p>
      )}
    </li>
  )
}
