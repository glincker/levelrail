import { useId, useState } from 'react'
import { WrenchGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { toast } from '@/components/ui/toast'
import { ApiError } from '../../lib/apiError'
import { formatChangeValue } from '../../lib/diagnosisFix'
import { findRepairFor } from '../../lib/repair'
import { useRepairActions, useRepairs } from '../../queries/repair'
import type {
  RepairProposal,
  RepairSession,
  RepairStatus,
} from '../../types/repair'
import { useDeployDetailT } from './useDeployDetailT'

const HTTP_LOCKED = 423

const STATUS_VARIANT: Record<
  RepairStatus,
  'success' | 'warning' | 'destructive' | 'muted'
> = {
  open: 'muted',
  applying: 'warning',
  awaiting_approval: 'warning',
  verifying: 'warning',
  fixed: 'success',
  exhausted: 'destructive',
  closed: 'muted',
}

// Repair session of one failed deploy: typed proposals, applied only on
// approval, reported fixed only once the new release is healthy.
export function RepairPanel({
  appName,
  deployId,
}: {
  appName: string
  deployId: string
}) {
  const { t } = useDeployDetailT()
  const headingId = useId()
  const { data: sessions } = useRepairs(appName)
  const { open, close } = useRepairActions(appName)
  const session = findRepairFor(sessions ?? [], deployId)
  const fail = (error: Error) => {
    toast.add({ title: error.message, type: 'error' })
  }

  return (
    <section
      aria-labelledby={headingId}
      className="space-y-3 rounded-lg border border-border p-3 text-sm"
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h3
          id={headingId}
          className="flex items-center gap-2 font-semibold text-foreground"
        >
          <WrenchGlassIcon className="size-5" aria-hidden="true" />
          {t('repair.title')}
        </h3>
        {session ? (
          <Badge variant={STATUS_VARIANT[session.status]} aria-live="polite">
            {t(`repair.status.${session.status}`)}
          </Badge>
        ) : null}
      </div>
      {session ? (
        <SessionBody appName={appName} session={session} />
      ) : (
        <p className="text-muted-foreground">{t('repair.intro')}</p>
      )}
      <div className="flex flex-wrap gap-2">
        {!session || session.status === 'closed' ? (
          <Button
            type="button"
            size="sm"
            disabled={open.isPending}
            onClick={() => {
              open.mutate(deployId, { onError: fail })
            }}
          >
            {t('repair.start')}
          </Button>
        ) : null}
        {session &&
        ['open', 'verifying', 'awaiting_approval'].includes(session.status) ? (
          <Button
            type="button"
            variant="ghost"
            size="sm"
            disabled={close.isPending}
            onClick={() => {
              close.mutate(session.id, { onError: fail })
            }}
          >
            {t('repair.close')}
          </Button>
        ) : null}
      </div>
    </section>
  )
}

function SessionBody({
  appName,
  session,
}: {
  appName: string
  session: RepairSession
}) {
  const { t } = useDeployDetailT()
  return (
    <div className="space-y-3">
      <p className="text-muted-foreground">
        {t('repair.attempts', {
          used: (session.prior_attempts ?? 0) + session.attempts.length,
          max: session.max_attempts,
        })}
      </p>
      {session.detail ? (
        <p className="break-words text-foreground">{session.detail}</p>
      ) : null}
      {session.attempts.length > 0 ? (
        <ol className="space-y-1">
          {session.attempts.map((a) => (
            <li key={a.n} className="text-xs text-muted-foreground">
              <span className="font-medium text-foreground">{a.label}</span>
              {': '}
              {t(`repair.outcome.${a.outcome}`)}
              {a.detail ? ` (${a.detail})` : ''}
            </li>
          ))}
        </ol>
      ) : null}
      {session.status === 'open' ? (
        <ul className="space-y-2">
          {session.proposals.map((p) => (
            <li key={`${p.code}-${p.n}`}>
              <ProposalRow
                appName={appName}
                sessionId={session.id}
                rev={session.rev}
                proposal={p}
              />
            </li>
          ))}
        </ul>
      ) : null}
    </div>
  )
}

function ProposalRow({
  appName,
  sessionId,
  rev,
  proposal,
}: {
  appName: string
  sessionId: string
  rev: number
  proposal: RepairProposal
}) {
  const { t } = useDeployDetailT()
  const confirmId = useId()
  const [reviewing, setReviewing] = useState(false)
  const [inputs, setInputs] = useState<Record<string, string>>({})
  const [confirm, setConfirm] = useState(false)
  const [reason, setReason] = useState('')
  const { approve } = useRepairActions(appName)
  const frozen =
    approve.error instanceof ApiError && approve.error.status === HTTP_LOCKED
  const missing = proposal.changes.some(
    (c) => c.needs_input && !(inputs[c.field] ?? '').trim(),
  )

  const apply = () => {
    approve.mutate(
      {
        id: sessionId,
        approval: {
          proposal: proposal.n,
          rev,
          inputs,
          confirm,
          override_freeze: reason.trim() !== '',
          override_reason: reason.trim(),
        },
      },
      {
        onError: (error) => {
          toast.add({ title: error.message, type: 'error' })
        },
      },
    )
  }

  return (
    <div className="space-y-2 rounded bg-muted/50 px-2 py-1.5">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <p className="text-foreground">{proposal.label}</p>
        {proposal.appliable ? (
          <Button
            type="button"
            variant="outline"
            size="sm"
            aria-expanded={reviewing}
            onClick={() => {
              setReviewing((v) => !v)
            }}
          >
            {reviewing ? t('repair.hide') : t('repair.review')}
          </Button>
        ) : (
          <Badge variant="muted">{t('repair.manual')}</Badge>
        )}
      </div>
      {proposal.hint ? (
        <p className="break-words text-xs text-muted-foreground">
          {proposal.hint}
        </p>
      ) : null}
      {reviewing ? (
        <div className="space-y-2">
          {proposal.changes.map((c) => (
            <div key={c.field} className="space-y-1">
              <p className="break-all font-mono text-xs text-foreground">
                {c.field}
              </p>
              {c.needs_input ? (
                <Input
                  type="password"
                  autoComplete="off"
                  aria-label={t('repair.valueFor', { field: c.field })}
                  value={inputs[c.field] ?? ''}
                  onChange={(e) => {
                    setInputs((prev) => ({
                      ...prev,
                      [c.field]: e.target.value,
                    }))
                  }}
                />
              ) : (
                <p className="break-all font-mono text-xs text-muted-foreground">
                  {c.from_hidden
                    ? t('repair.hidden')
                    : formatChangeValue(c.field, c.from ?? '')}
                  {' -> '}
                  {formatChangeValue(c.field, c.to ?? '')}
                </p>
              )}
            </div>
          ))}
          <label
            htmlFor={confirmId}
            className="flex items-center gap-2 text-xs text-foreground"
          >
            <Checkbox
              id={confirmId}
              checked={confirm}
              onCheckedChange={(v) => {
                setConfirm(v === true)
              }}
            />
            {t('repair.confirmProtected')}
          </label>
          {frozen ? (
            <Input
              aria-label={t('repair.overrideReason')}
              placeholder={t('repair.overrideReason')}
              value={reason}
              onChange={(e) => {
                setReason(e.target.value)
              }}
            />
          ) : null}
          <Button
            type="button"
            size="sm"
            disabled={approve.isPending || missing}
            onClick={apply}
          >
            {approve.isPending ? t('repair.applying') : t('repair.approve')}
          </Button>
        </div>
      ) : null}
    </div>
  )
}

// ref: f0fc967a1549
