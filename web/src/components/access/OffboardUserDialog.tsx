import { useEffect, useId, useState, type ReactNode } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link, useBlocker } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { formatDate, formatDateTime } from '@/lib/formatDate'
import { ApiError } from '../../lib/apiError'
import {
  fetchUserOffboarding,
  useOffboardUser,
  userOffboardingKey,
  type OffboardingBlocker,
  type OffboardingItem,
  type OffboardUserResult,
  type UserOffboardingPlan,
} from '../../queries/userOffboarding'
import type { UserResource } from '../../queries/users'

const STEPS = [
  'sign_in',
  'tokens',
  'sessions',
  'invites',
  'memberships',
  'account',
  'mailboxes',
]

const STATUS_TONE: Record<string, string> = {
  done: 'text-tone-success',
  failed: 'text-tone-danger',
  not_run: 'text-tone-warning',
  pending: 'text-tone-warning',
}

// An ended session must still reach sign in.
const leavingForAnotherPage = ({ next }: { next: { pathname: string } }) =>
  next.pathname !== '/login'

export default function OffboardUserDialog({
  user,
  onClose,
}: Readonly<{ user: UserResource; onClose: () => void }>) {
  const { t } = useTranslation('access')
  const id = useId()
  const [typed, setTyped] = useState('')
  const [keepUser, setKeepUser] = useState(false)
  const offboard = useOffboardUser()
  const running = offboard.isPending
  const result = offboard.data
  const query = useQuery({
    queryKey: userOffboardingKey(user.id),
    queryFn: () => fetchUserOffboarding(user.id),
    gcTime: 0,
    staleTime: Infinity,
    retry: false,
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
  })

  useBlocker({
    shouldBlockFn: leavingForAnotherPage,
    disabled: !running,
    enableBeforeUnload: false,
  })
  // Leaving halfway would hide which steps ran.
  useEffect(() => {
    if (!running) return
    const warn = (e: BeforeUnloadEvent) => {
      e.preventDefault()
    }
    window.addEventListener('beforeunload', warn)
    return () => {
      window.removeEventListener('beforeunload', warn)
    }
  }, [running])

  const plan = query.isError ? undefined : query.data
  const blockers =
    plan?.blockers.filter((b) => !(keepUser && b.removal_only)) ?? []
  const allowed = keepUser ? plan?.can_disable : plan?.can_remove
  const reviewing = !!plan && !running && !result && !offboard.isError
  const ready =
    reviewing &&
    !!allowed &&
    !query.isFetching &&
    typed.trim().toLowerCase() === plan.user.email.toLowerCase()

  function checkAgain() {
    offboard.reset()
    setTyped('')
    void query.refetch()
  }

  const again =
    query.isError ||
    offboard.isError ||
    result?.outcome === 'incomplete' ||
    (reviewing && blockers.length > 0)

  return (
    <ModalShell
      open
      onOpenChange={(next) => {
        if (!next && !running) onClose()
      }}
      size="md"
      keepOpenOnOutsidePress
      title={t('offboarding.title', { email: user.email })}
      subtitle={t('offboarding.description')}
    >
      <div className="space-y-4">
        {query.isPending ? (
          <p role="status" className="text-sm text-muted-foreground">
            {t('offboarding.loading')}
          </p>
        ) : null}
        {query.isError ? (
          <Problem>
            {query.error instanceof ApiError && query.error.status === 403
              ? t('offboarding.noPermission')
              : t('offboarding.loadFailed', { reason: query.error.message })}
          </Problem>
        ) : null}

        {plan && !running && !result ? (
          <>
            {blockers.length > 0 ? <Blockers blockers={blockers} /> : null}
            <PlanSummary plan={plan} />
          </>
        ) : null}

        {running || result ? (
          <Progress result={result} keepUser={keepUser} />
        ) : null}
        {offboard.isError ? (
          <Problem>
            {offboard.error instanceof ApiError &&
            offboard.error.code === 'plan_changed'
              ? t('offboarding.planChanged')
              : t('offboarding.runFailed', { reason: offboard.error.message })}
          </Problem>
        ) : null}

        {reviewing && plan.can_disable ? (
          <div className="space-y-3">
            <div className="flex items-start gap-2">
              <Checkbox
                id={`${id}-keep`}
                aria-describedby={keepUser ? `${id}-keep-hint` : undefined}
                checked={keepUser}
                onCheckedChange={(checked) => {
                  setKeepUser(checked)
                }}
              />
              <Label htmlFor={`${id}-keep`}>{t('offboarding.keepUser')}</Label>
            </div>
            {keepUser ? (
              <p
                id={`${id}-keep-hint`}
                className="text-sm text-muted-foreground"
              >
                {t('offboarding.keepHint')}
              </p>
            ) : null}
            {allowed ? (
              <div className="space-y-1.5">
                <Label htmlFor={`${id}-email`}>
                  {t('offboarding.typeEmail', { email: plan.user.email })}
                </Label>
                <Input
                  id={`${id}-email`}
                  value={typed}
                  autoComplete="off"
                  spellCheck={false}
                  className="font-mono"
                  onChange={(event) => {
                    setTyped(event.target.value)
                  }}
                />
              </div>
            ) : null}
          </div>
        ) : null}
      </div>
      <ModalFooter
        status={
          running ? (
            <span role="status">{t('offboarding.keepOpen')}</span>
          ) : undefined
        }
      >
        <Button
          type="button"
          variant="outline"
          disabled={running}
          onClick={onClose}
        >
          {result ? t('offboarding.close') : t('offboarding.cancel')}
        </Button>
        {again ? (
          <Button
            type="button"
            variant="outline"
            disabled={query.isFetching}
            onClick={checkAgain}
          >
            {t('offboarding.checkAgain')}
          </Button>
        ) : null}
        {plan && !result && !offboard.isError ? (
          <Button
            type="button"
            variant="destructive"
            writeAction
            disabled={!ready}
            onClick={() => {
              offboard.mutate({
                id: user.id,
                planHash: plan.plan_hash,
                keepUser,
              })
            }}
          >
            {running
              ? t('offboarding.running')
              : keepUser
                ? t('offboarding.confirmDisable')
                : t('offboarding.confirmRemove')}
          </Button>
        ) : null}
      </ModalFooter>
    </ModalShell>
  )
}

function Problem({ children }: Readonly<{ children: ReactNode }>) {
  return (
    <Alert variant="destructive">
      <TriangleAlertGlassIcon className="text-tone-warning" size="1.7em" />
      <AlertDescription>{children}</AlertDescription>
    </Alert>
  )
}

function Blockers({ blockers }: Readonly<{ blockers: OffboardingBlocker[] }>) {
  const { t } = useTranslation('access')
  return (
    <Alert variant="destructive">
      <TriangleAlertGlassIcon className="text-tone-warning" size="1.7em" />
      <AlertTitle>{t('offboarding.blockedTitle')}</AlertTitle>
      <AlertDescription>
        <ul className="list-disc space-y-0.5 pl-4">
          {blockers.map((b) => (
            <li
              key={`${b.code}/${b.resource_id ?? ''}/${b.resource_name ?? ''}`}
              className="break-words"
            >
              {t(`offboarding.blocker.${b.code}`, {
                name: b.resource_name || b.resource_id,
                defaultValue: b.code,
              })}
              {b.code === 'team_owner' ? (
                <>
                  {' '}
                  <Link to="/settings/teams" className="underline">
                    {t('offboarding.openTeams')}
                  </Link>
                </>
              ) : null}
            </li>
          ))}
        </ul>
      </AlertDescription>
    </Alert>
  )
}

function Progress({
  result,
  keepUser,
}: Readonly<{ result?: OffboardUserResult; keepUser: boolean }>) {
  const { t } = useTranslation('access')
  const pending = result?.pending_mailboxes ?? []
  const rows =
    result?.steps ??
    STEPS.filter((step) => !(keepUser && step === 'account')).map((step) => ({
      step,
      status: 'running',
      count: 0,
    }))
  return (
    <div className="space-y-3">
      <ol
        aria-label={t('offboarding.progressLabel')}
        aria-busy={!result}
        className="space-y-1"
      >
        {rows.map((s) => (
          <li
            key={s.step}
            className="flex items-center justify-between gap-2 text-sm"
          >
            <span>
              {t(`offboarding.step.${s.step}`, { defaultValue: s.step })}
            </span>
            <span className={STATUS_TONE[s.status] ?? 'text-muted-foreground'}>
              {t(`offboarding.status.${s.status}`, { defaultValue: s.status })}
            </span>
          </li>
        ))}
      </ol>
      {result?.outcome === 'incomplete' ? (
        <Problem>{t('offboarding.outcome.incomplete')}</Problem>
      ) : null}
      {pending.length > 0 ? (
        <Problem>
          {t('offboarding.pendingMail', { list: pending.join(', ') })}
        </Problem>
      ) : null}
      {result && result.outcome !== 'incomplete' && pending.length === 0 ? (
        <p role="status" className="text-sm text-tone-success">
          {t(`offboarding.outcome.${result.outcome}`, { email: result.email })}
        </p>
      ) : null}
    </div>
  )
}

function Section({
  title,
  lines,
}: Readonly<{ title: string; lines: { key: string; text: string }[] }>) {
  if (lines.length === 0) return null
  return (
    <section className="space-y-1">
      <h3 className="font-medium text-foreground">{title}</h3>
      <ul className="max-h-40 space-y-0.5 overflow-y-auto text-muted-foreground">
        {lines.map((l) => (
          <li key={l.key} className="break-words">
            {l.text}
          </li>
        ))}
      </ul>
    </section>
  )
}

function PlanSummary({ plan }: Readonly<{ plan: UserOffboardingPlan }>) {
  const { t } = useTranslation('access')
  const never = t('offboarding.never')
  const day = (iso?: string) => (iso ? formatDate(new Date(iso)) : never)
  const items = (list: OffboardingItem[]) =>
    list.map((it) => {
      const name = it.name || it.id
      const kind = t(`offboarding.kind.${it.kind}`, { defaultValue: it.kind })
      return {
        key: `${it.kind}/${it.id}`,
        text:
          it.target && it.target !== name
            ? t('offboarding.itemOn', { kind, name, target: it.target })
            : t('offboarding.item', { kind, name }),
      }
    })
  const holds =
    plan.tokens.length +
    plan.sessions.length +
    plan.invites.length +
    plan.memberships.length +
    plan.mailboxes.length +
    plan.stops.length
  return (
    <div className="space-y-3 text-sm">
      {holds === 0 ? (
        <p className="text-muted-foreground">{t('offboarding.empty')}</p>
      ) : null}
      <Section
        title={t('offboarding.tokensTitle')}
        lines={plan.tokens.map((tok) => ({
          key: tok.id,
          text: t('offboarding.token', {
            name: tok.name,
            kind: t(`offboarding.tokenKind.${tok.kind}`, {
              defaultValue: tok.kind,
            }),
            used: day(tok.last_used_at),
            expires: day(tok.expires_at),
          }),
        }))}
      />
      <Section
        title={t('offboarding.sessionsTitle')}
        lines={plan.sessions.map((s) => ({
          key: s.id,
          text: t('offboarding.session', {
            browser: s.browser,
            address: s.address,
            seen: formatDateTime(new Date(s.last_seen_at)),
          }),
        }))}
      />
      <Section
        title={t('offboarding.invitesTitle')}
        lines={items(plan.invites)}
      />
      <Section
        title={t('offboarding.teamsTitle')}
        lines={plan.memberships.map((m) => ({
          key: m.team_id,
          text: t('offboarding.team', {
            name: m.team_name || m.team_id,
            role: t(`offboarding.role.${m.role}`, { defaultValue: m.role }),
          }),
        }))}
      />
      <Section
        title={t('offboarding.mailboxesTitle')}
        lines={plan.mailboxes.map((m) => ({ key: m.address, text: m.address }))}
      />
      <Section title={t('offboarding.stopsTitle')} lines={items(plan.stops)} />
      <Section title={t('offboarding.staysTitle')} lines={items(plan.stays)} />
      <Section
        title={t('offboarding.unknownTitle')}
        lines={plan.not_tracked.map((code) => ({
          key: code,
          text: t(`offboarding.unknown.${code}`, { defaultValue: code }),
        }))}
      />
    </div>
  )
}

// ref: 6275ab6c63f7
