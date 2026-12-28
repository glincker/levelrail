import { useEffect, useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { NativeSelect } from '@/components/ui/native-select'
import { RemovableChip } from '@/components/ui/removable-chip'
import {
  Sheet,
  SheetBody,
  SheetContent,
  SheetDescription,
  SheetFooter,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import { dnsZonesQueryOptions } from '../../../queries/dns'
import { sessionQueryOptions } from '../../../queries/security'
import { stepValue } from './stepValue'
import {
  isActiveRollout,
  protectKeys,
  useProtectApply,
  useProtectClosePorts,
  useProtectPlan,
  useProtectRollback,
  type ProtectPlan,
  type ProtectStatus,
  type Rollout,
} from '../../../queries/cloudflareProtect'
import { ApiError } from '../../../lib/apiError'
import { useHubStepUp } from '../../../hooks/useHubStepUp'
import { protectMessage } from './protectErrors'
import { CopyChip } from '../CopyChip'
import { ConfirmButton } from './PostureCard'

const BREAK_GLASS = 'levelrail-cli cloudflare protect rollback'
const TICK_MS = 1_000
const HOST_PLACEHOLDER = 'levelrail.example.com'

interface Principal {
  kind: 'email' | 'domain'
  value: string
}

// An entry with an at sign inside is an email; anything else is a whole domain.
function parsePrincipal(raw: string): Principal | null {
  const v = raw.trim().toLowerCase().replace(/^@/, '')
  if (v === '') return null
  return v.includes('@')
    ? { kind: 'email', value: v }
    : { kind: 'domain', value: v }
}

function useCountdown(expiresAt: string | null): number | null {
  const [now, setNow] = useState(() => Date.now())
  useEffect(() => {
    if (!expiresAt) return undefined
    const id = window.setInterval(() => setNow(Date.now()), TICK_MS)
    return () => window.clearInterval(id)
  }, [expiresAt])
  if (!expiresAt) return null
  return Math.max(0, Math.floor((Date.parse(expiresAt) - now) / 1000))
}

const clock = (s: number) =>
  `${Math.floor(s / 60)}:${String(s % 60).padStart(2, '0')}`

function RolloutErrors({ rollout }: Readonly<{ rollout: Rollout }>) {
  const { t } = useTranslation('cloudflareHub')
  const bad = rollout.steps.filter((s) => s.error)
  return (
    <div className="grid gap-2">
      <p className="text-sm font-medium">
        {t('protect.failTitle', { state: t(`protect.state.${rollout.state}`) })}
      </p>
      {bad.length === 0 ? (
        <p className="text-xs text-muted-foreground">
          {t('protect.failNoStep')}
        </p>
      ) : (
        <ul className="grid gap-1">
          {bad.map((s) => (
            <li key={s.id} className="text-xs break-words">
              <span className="font-mono">{s.id}</span>
              <span className="ml-1 text-destructive">
                {t('protect.stepFailed')}
              </span>
            </li>
          ))}
        </ul>
      )}
      <p className="text-xs text-muted-foreground">{t('protect.failHelp')}</p>
    </div>
  )
}

function PlanForm({
  status,
  onPlan,
  busy,
}: Readonly<{
  status: ProtectStatus
  busy: boolean
  onPlan: (hostname: string, zone: string, who: Principal[]) => void
}>) {
  const { t } = useTranslation('cloudflareHub')
  const zones = useQuery(dnsZonesQueryOptions())
  const session = useQuery(sessionQueryOptions())
  const names = (zones.data?.zones ?? [])
    .filter((z) => z.provider === 'cloudflare')
    .map((z) => z.name)
  const zoneState = zones.isPending
    ? 'loading'
    : zones.isError
      ? 'error'
      : names.length === 0
        ? 'empty'
        : 'ready'
  const [hostname, setHostname] = useState(status.hostname ?? '')
  const [zone, setZone] = useState('')
  const [who, setWho] = useState<Principal[]>([])
  const [draft, setDraft] = useState('')
  const [touched, setTouched] = useState(false)
  // Prefill once the lists arrive; the user's own edits always win.
  const host = hostname.trim().toLowerCase()
  const guess =
    names.find((n) => host === n || host.endsWith(`.${n}`)) ?? names[0] ?? ''
  const zoneValue = zone || guess
  const seed = parsePrincipal(session.data?.username ?? '')
  const list = touched || seed?.kind !== 'email' ? who : [seed]
  const add = () => {
    const p = parsePrincipal(draft)
    if (p && !list.some((x) => x.value === p.value)) {
      setWho([...list, p])
      setTouched(true)
    }
    setDraft('')
  }
  const submit = (e: FormEvent) => {
    e.preventDefault()
    onPlan(host, zoneValue, list)
  }
  const ready = host !== '' && zoneValue !== '' && list.length > 0
  return (
    <form id="protect-plan" onSubmit={submit} className="grid gap-3 p-4">
      <div className="grid gap-3 sm:grid-cols-2">
        <label className="grid gap-1 text-xs font-medium">
          {t('protect.hostname')}
          <Input
            value={hostname}
            onChange={(e) => setHostname(e.target.value)}
            placeholder={HOST_PLACEHOLDER}
            autoComplete="off"
            required
          />
        </label>
        <div className="grid gap-1 text-xs font-medium">
          <label htmlFor="protect-zone">{t('protect.zone')}</label>
          <NativeSelect
            id="protect-zone"
            value={zoneValue}
            onChange={(e) => setZone(e.target.value)}
            disabled={zoneState !== 'ready'}
            required
          >
            {zoneState === 'loading' ? (
              <option value="">{t('protect.zoneLoading')}</option>
            ) : null}
            {zoneState === 'error' || zoneState === 'empty' ? (
              <option value="">{t('protect.zoneNone')}</option>
            ) : null}
            {names.map((n) => (
              <option key={n} value={n}>
                {n}
              </option>
            ))}
          </NativeSelect>
          {zoneState === 'error' ? (
            <span role="alert" className="flex items-center gap-2 font-normal">
              {t('protect.zoneError')}
              <Button
                type="button"
                size="sm"
                variant="outline"
                onClick={() => void zones.refetch()}
              >
                {t('protect.retry')}
              </Button>
            </span>
          ) : null}
          {zoneState === 'empty' ? (
            <span className="font-normal text-muted-foreground">
              {t('protect.zoneEmpty')}
            </span>
          ) : null}
        </div>
      </div>
      <div className="grid gap-1">
        <label htmlFor="protect-who" className="text-xs font-medium">
          {t('protect.access')}
        </label>
        <div className="flex gap-2">
          <Input
            id="protect-who"
            value={draft}
            onChange={(e) => setDraft(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === 'Enter') {
                e.preventDefault()
                add()
              }
            }}
            placeholder={t('protect.accessPlaceholder')}
            autoComplete="off"
          />
          <Button type="button" variant="outline" onClick={add}>
            {t('protect.accessAdd')}
          </Button>
        </div>
        <ul className="flex flex-wrap gap-1.5" aria-label={t('protect.access')}>
          {list.map((p) => (
            <li key={p.value}>
              <RemovableChip
                label={p.kind === 'domain' ? `@${p.value}` : p.value}
                onRemove={() => {
                  setWho(list.filter((x) => x.value !== p.value))
                  setTouched(true)
                }}
              />
            </li>
          ))}
        </ul>
        {list.length === 0 ? (
          <p className="text-xs text-muted-foreground">
            {t('protect.accessRequired')}
          </p>
        ) : null}
      </div>
      <div>
        <Button type="submit" disabled={!ready || busy}>
          {busy ? t('protect.planning') : t('protect.review')}
        </Button>
      </div>
    </form>
  )
}

function Review({ plan }: Readonly<{ plan: ProtectPlan }>) {
  const { t } = useTranslation('cloudflareHub')
  return (
    <div className="grid gap-3 p-4">
      {plan.steps.length === 0 ? (
        <p className="text-sm text-muted-foreground">
          {t('protect.planEmpty')}
        </p>
      ) : null}
      <ol aria-label={t('protect.steps.review')} className="grid gap-1">
        {plan.steps.map((s) => (
          <li key={s.id} className="rounded-lg bg-muted/40 px-3 py-2">
            <p className="flex items-center gap-2 text-sm font-medium">
              {s.title}
              {s.critical ? (
                <Badge variant="warning">{t('protect.critical')}</Badge>
              ) : null}
            </p>
            <p className="text-xs break-words text-muted-foreground">
              {s.detail}
            </p>
            {s.before || s.after ? (
              <p className="mt-1 font-mono text-xs break-words">
                {s.before ? (
                  <span className="text-muted-foreground line-through">
                    {stepValue(s.before)}
                  </span>
                ) : null}
                {s.before && s.after ? ' ' : ''}
                {s.after ? <span>{stepValue(s.after)}</span> : null}
              </p>
            ) : null}
          </li>
        ))}
      </ol>
      <div className="grid gap-1 text-xs">
        <p className="font-medium">{t('protect.bypass')}</p>
        <ul className="flex flex-wrap gap-1.5">
          {plan.bypass_paths.map((p) => (
            <li key={p} className="rounded-md bg-muted px-2 py-1 font-mono">
              {p}
            </li>
          ))}
        </ul>
        <p className="mt-1">
          {`${t('protect.token')}: `}
          <span className="font-mono">{plan.service_token.name}</span>
        </p>
        <p className="text-muted-foreground">
          {t('protect.revertNote', { count: plan.revert_minutes })}
        </p>
      </div>
    </div>
  )
}

function Verify({ rollout }: Readonly<{ rollout: Rollout }>) {
  const { t } = useTranslation('cloudflareHub')
  const left = useCountdown(rollout.expires_at)
  return (
    <div className="grid gap-3 p-4">
      <p className="text-sm">
        {t('protect.verifyOpen', { host: rollout.confirm_host })}
      </p>
      <p className="text-xs text-muted-foreground">{t('protect.verifyHelp')}</p>
      {left === null ? null : (
        <p role="timer" className="text-2xl font-semibold tabular-nums">
          {t('protect.countdown', { time: clock(left) })}
        </p>
      )}
      <ConfirmButton rollout={rollout} />
      <p role="status" className="text-xs text-muted-foreground">
        {t('protect.waiting')}
      </p>
    </div>
  )
}

export default function ProtectSheet({
  status,
  canWrite,
  app,
  onClose,
}: Readonly<{
  status: ProtectStatus
  canWrite: boolean
  app?: string
  onClose: () => void
}>) {
  const { t } = useTranslation('cloudflareHub')
  const plan = useProtectPlan()
  const apply = useProtectApply()
  const close = useProtectClosePorts()
  const rollback = useProtectRollback()
  const queryClient = useQueryClient()
  const [secret, setSecret] = useState('')
  const [commands, setCommands] = useState<string[]>([])
  const [failed, setFailed] = useState<Rollout | null>(null)
  const [drafted, setDrafted] = useState<ProtectPlan | null>(null)
  const [fresh, setFresh] = useState(!isActiveRollout(status.rollout))
  const [dryOk, setDryOk] = useState(false)
  const [error, setError] = useState('')
  const stepUp = useHubStepUp('cloudflare', (e) =>
    setError(protectMessage(e, t)),
  )
  const rollout = fresh ? null : (status.rollout ?? failed)
  const state = rollout?.state
  const stage = !rollout
    ? drafted
      ? 'review'
      : 'plan'
    : state === 'pending_verify'
      ? 'verify'
      : state === 'confirmed' || state === 'closing'
        ? 'close'
        : state === 'closed'
          ? 'done'
          : 'failed'
  const order = ['plan', 'review', 'verify', 'close', 'done'] as const
  const busy = apply.isPending || close.isPending

  const onPlan = (
    hostname: string,
    zone: string,
    who: { kind: string; value: string }[],
  ) => {
    setError('')
    plan.mutate(
      {
        target: status.target,
        app,
        hostname,
        zone,
        access: {
          emails: who.filter((p) => p.kind === 'email').map((p) => p.value),
          email_domains: who
            .filter((p) => p.kind === 'domain')
            .map((p) => p.value),
        },
      },
      { onSuccess: setDrafted, onError: (e) => setError(protectMessage(e, t)) },
    )
  }
  const doApply = () => {
    if (!drafted) return
    setError('')
    const go = async () => {
      try {
        const res = await apply.mutateAsync({
          plan_id: drafted.plan_id,
          dry_run: false,
        })
        // The token secret is returned once; it lives only in this state.
        setSecret(res.service_token_secret ?? '')
        setFailed(res.state === 'failed' ? res : null)
        setFresh(false)
      } catch (e) {
        if (e instanceof ApiError && e.code === 'rollout_active') {
          setError(t('protect.rolloutActive'))
          setFresh(false)
          await queryClient.invalidateQueries({ queryKey: protectKeys.all })
          return
        }
        throw e
      }
    }
    void stepUp.run(go, t('protect.stepUpReason'))
  }
  const dryRun = () => {
    if (!rollout) return
    setError('')
    close.mutate(
      { rollout_id: rollout.id, dry_run: true },
      {
        onSuccess: () => setDryOk(true),
        onError: (e) => setError(protectMessage(e, t)),
      },
    )
  }
  const doClose = () => {
    if (!rollout) return
    setError('')
    void stepUp.run(async () => {
      const res = await close.mutateAsync({ rollout_id: rollout.id })
      setCommands(res.commands ?? [])
    }, t('protect.stepUpReason'))
  }
  const doRollback = () => {
    setError('')
    rollback.mutate(
      { rollout_id: rollout?.id },
      { onError: (e) => setError(protectMessage(e, t)) },
    )
  }
  const idx = order.indexOf(stage === 'failed' ? 'verify' : stage)
  return (
    <Sheet open onOpenChange={(o) => !o && onClose()}>
      <SheetContent className="overflow-y-auto sm:max-w-lg">
        <SheetHeader>
          <SheetTitle>{t('protect.title')}</SheetTitle>
          <SheetDescription>{t('protect.sheetDesc')}</SheetDescription>
          <ol
            className="flex flex-wrap gap-1.5"
            aria-label={t('protect.stepsLabel')}
          >
            {order.map((id, i) => (
              <li
                key={id}
                aria-current={i === idx ? 'step' : undefined}
                className={`rounded-full px-2.5 py-0.5 text-xs ${i === idx ? 'bg-foreground text-background' : i < idx ? 'bg-tone-success-soft text-tone-success' : 'bg-muted text-muted-foreground'}`}
              >
                {t(`protect.steps.${id}`)}
              </li>
            ))}
          </ol>
        </SheetHeader>
        <SheetBody>
          {stage === 'plan' ? (
            <PlanForm status={status} busy={plan.isPending} onPlan={onPlan} />
          ) : null}
          {stage === 'review' && drafted ? <Review plan={drafted} /> : null}
          {secret ? (
            <div className="grid gap-2 p-4">
              <p className="text-sm font-medium">{t('protect.secretTitle')}</p>
              <p className="text-xs text-muted-foreground">
                {t('protect.secretHint')}
              </p>
              <CopyChip scope={secret} />
              <div>
                <Button
                  size="sm"
                  variant="outline"
                  onClick={() => setSecret('')}
                >
                  {t('protect.secretDone')}
                </Button>
              </div>
            </div>
          ) : null}
          {stage === 'verify' && rollout ? <Verify rollout={rollout} /> : null}
          {stage === 'close' ? (
            <div className="grid gap-3 p-4">
              <p className="text-sm">{t('protect.closeHelp')}</p>
              {state === 'closing' ? (
                <p role="status" className="text-xs text-muted-foreground">
                  {t('protect.state.closing')}
                </p>
              ) : null}
              <div className="flex gap-2">
                <Button
                  variant="outline"
                  disabled={busy || !canWrite}
                  onClick={dryRun}
                >
                  {t('protect.dryRun')}
                </Button>
                <Button
                  disabled={
                    busy || !canWrite || !dryOk || state !== 'confirmed'
                  }
                  onClick={doClose}
                >
                  {t('protect.closePorts')}
                </Button>
              </div>
              {commands.length > 0 ? (
                <div className="grid gap-1.5">
                  <p className="text-xs font-medium">
                    {t('protect.closeCommands')}
                  </p>
                  <p className="text-xs text-muted-foreground">
                    {t('protect.closeManual')}
                  </p>
                  {commands.map((c) => (
                    <CopyChip key={c} scope={c} />
                  ))}
                </div>
              ) : null}
              {dryOk ? (
                <p role="status" className="text-xs text-tone-success">
                  {t('protect.dryRunOk')}
                </p>
              ) : null}
            </div>
          ) : null}
          {stage === 'done' && rollout ? (
            <div className="grid gap-1 p-4">
              <p className="text-sm font-medium">{t('protect.doneTitle')}</p>
              <p className="text-sm text-muted-foreground">
                {t('protect.doneBody', { host: rollout.hostname })}
              </p>
            </div>
          ) : null}
          {stage === 'failed' && rollout ? (
            <div className="grid gap-3 p-4">
              <RolloutErrors rollout={rollout} />
              <div>
                <Button
                  variant="outline"
                  onClick={() => {
                    setFresh(true)
                    setDrafted(null)
                  }}
                >
                  {t('protect.startOver')}
                </Button>
              </div>
            </div>
          ) : null}
          {error ? (
            <p role="alert" className="px-4 pb-3 text-xs text-destructive">
              {error}
            </p>
          ) : null}
          <div className="grid gap-1 border-t border-border p-4">
            <p className="text-xs font-medium">{t('protect.breakGlass')}</p>
            <CopyChip scope={BREAK_GLASS} />
          </div>
        </SheetBody>
        <SheetFooter>
          {isActiveRollout(rollout) ? (
            <Button
              variant="destructive"
              disabled={rollback.isPending}
              onClick={doRollback}
            >
              {t('protect.rollback')}
            </Button>
          ) : null}
          {stage === 'review' ? (
            <>
              <Button variant="outline" onClick={() => setDrafted(null)}>
                {t('protect.back')}
              </Button>
              <Button disabled={!canWrite || busy} onClick={doApply}>
                {t('protect.apply')}
              </Button>
            </>
          ) : null}
          {stage === 'done' ? (
            <Button onClick={onClose}>{t('protect.finish')}</Button>
          ) : null}
        </SheetFooter>
        {stepUp.dialog}
      </SheetContent>
    </Sheet>
  )
}

// ref: cef7f49af85a
