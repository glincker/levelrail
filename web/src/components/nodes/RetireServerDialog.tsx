import { useEffect, useId, useRef, useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useBlocker, useNavigate } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { ModalShell } from '@/components/ui/modal-shell'
import { toast } from '@/components/ui/toast'
import { ApiError } from '../../lib/apiError'
import { formatSize } from '../../lib/format'
import {
  fetchNodeDrain,
  fetchNodeRetirePlan,
  NODE_DRAIN_POLL_MS,
  startNodeDrain,
} from '../../queries/nodeMoves'
import {
  fetchNodeProvisions,
  nodeProviderKeys,
  nodeProvisionKeys,
  retireNodeProvision,
  useNodeProvisions,
} from '../../queries/nodeProvision'
import { deleteNode, fetchNode, nodeKeys } from '../../queries/nodes'
import type {
  NodeDrain,
  NodeDrainPlanItem,
  RetireCloudServer,
  RetireVolume,
} from '../../types/nodeMoves'
import { useDestroyedNotice } from './useDestroyedNotice'
import { CheckDestroyAgain } from './DestroyServerAction'
import { NodeDrainProgress } from './NodeDrainProgress'

// Closing is blocked during a run, so every step needs an end.
const READ_LIMIT_MS =
  Number(import.meta.env.VITE_RETIRE_READ_TIMEOUT_MS) || 60_000
const WRITE_LIMIT_MS =
  Number(import.meta.env.VITE_RETIRE_WRITE_TIMEOUT_MS) || 180_000
const DRAIN_LIMIT_MS =
  Number(import.meta.env.VITE_RETIRE_DRAIN_TIMEOUT_MS) || 3_600_000

interface RetirePlan {
  name: string
  isLocal: boolean
  schedulable: boolean
  items: NodeDrainPlanItem[]
  moves: number
  server?: RetireCloudServer
  cloudProblem: string
  replicas: string[]
  containers: string[]
  volumes: RetireVolume[]
  moving: string
  unverified: string
  // Everything the user confirms; volume sizes change all the time, so they are left out.
  signature: string
}

// 'unsupported' is a server that would ignore the retire conditions on the delete.
type Loaded = RetirePlan | 'unsupported' | 'retired'

const STEPS = ['drain', 'check', 'destroy', 'remove'] as const
type Step = (typeof STEPS)[number]
type StepState = 'waiting' | 'running' | 'done' | 'skipped' | 'failed'
type Steps = Record<Step, StepState>

interface Outcome {
  kind:
    | 'changed'
    | 'kept'
    | 'unconfirmed'
    | 'removing'
    | 'record'
    | 'leftEarly'
    | 'left'
  reason: string
}

const WAITING: Steps = {
  drain: 'waiting',
  check: 'waiting',
  destroy: 'waiting',
  remove: 'waiting',
}

async function loadRetirePlan(
  nodeId: string,
  signal?: AbortSignal,
): Promise<Loaded> {
  let node
  try {
    node = await fetchNode(nodeId, signal)
  } catch (err) {
    if (!(err instanceof ApiError && err.status === 404)) throw err
    const rows = (await fetchNodeProvisions(signal)).filter(
      (p) => p.node_id === nodeId,
    )
    if (rows.length > 0 && rows.every((p) => p.status === 'destroyed')) {
      return 'retired'
    }
    throw err
  }
  const drain = await fetchNodeRetirePlan(nodeId, signal)
  const check = drain.retire
  if (!check) return 'unsupported'
  const plan = {
    name: node.name || nodeId,
    isLocal: node.is_local,
    items: drain.items ?? [],
    moves: drain.moves,
    server: check.cloud_server,
    cloudProblem: check.cloud_problem ?? '',
    replicas: check.replicas ?? [],
    containers: check.containers ?? [],
    volumes: check.volumes ?? [],
    moving: check.moving ?? '',
    unverified: check.unverified ?? '',
  }
  return {
    ...plan,
    schedulable: node.schedulable,
    signature: JSON.stringify({
      ...plan,
      volumes: plan.volumes.map((v) => [v.name, v.moved_from ?? '']),
    }),
  }
}

function useBlockers() {
  const { t } = useTranslation(['nodes', 'nodeRetire'])
  return (plan: RetirePlan): string[] => {
    const out: string[] = []
    if (plan.isLocal) out.push(t('nodeRetire:blocker.local'))
    for (const it of plan.items) {
      if (!it.target_node) {
        out.push(
          t('nodeRetire:blocker.stays', {
            kind: it.kind,
            name: it.name,
            reason: it.reason ?? '',
          }),
        )
      }
    }
    for (const app of plan.replicas) {
      out.push(t('nodeRetire:blocker.replica', { app }))
    }
    if (plan.moving) out.push(plan.moving)
    if (plan.cloudProblem) out.push(plan.cloudProblem)
    else if (!plan.server) out.push(t('nodeRetire:blocker.noServer'))
    if (plan.server?.gone) return out
    if (plan.unverified) {
      out.push(t('nodeRetire:blocker.unverified', { reason: plan.unverified }))
      return out
    }
    // While something still has to move, its own containers and volumes are expected.
    const settled = plan.items.length === 0
    if (settled && plan.containers.length > 0) {
      out.push(
        t('nodeRetire:blocker.containers', {
          names: plan.containers.join(', '),
        }),
      )
    }
    for (const v of plan.volumes) {
      if (v.moved_from) {
        out.push(
          t('nodeRetire:blocker.oldCopy', { name: v.name, from: v.moved_from }),
        )
      } else if (settled) {
        out.push(t('nodeRetire:blocker.volume', { name: v.name }))
      }
    }
    return out
  }
}

function sameServer(a: RetireCloudServer, b?: RetireCloudServer): boolean {
  return (
    !!b &&
    a.provision_id === b.provision_id &&
    a.provider === b.provider &&
    a.server_id === b.server_id &&
    a.ip_address === b.ip_address &&
    !!a.gone === !!b.gone
  )
}

async function nodeIsGone(nodeId: string): Promise<boolean> {
  try {
    await fetchNode(nodeId)
    return false
  } catch (err) {
    if (err instanceof ApiError && err.status === 404) return true
    throw err
  }
}

function sleep(ms: number): Promise<void> {
  return new Promise((resolve) => setTimeout(resolve, ms))
}

function within<T>(work: Promise<T>, ms: number, late: string): Promise<T> {
  let timer: ReturnType<typeof setTimeout>
  const limit = new Promise<never>((_resolve, reject) => {
    timer = setTimeout(() => {
      reject(new Error(late))
    }, ms)
  })
  return Promise.race([work, limit]).finally(() => {
    clearTimeout(timer)
  })
}

function reasonOf(err: unknown): string {
  return err instanceof Error ? err.message : String(err)
}

// Drain, check again, destroy, confirm. It stops at the first doubt and never forces.
export default function RetireServerDialog({
  nodeId,
  onClose,
}: {
  nodeId: string
  onClose: () => void
}) {
  const { t } = useTranslation(['nodes', 'nodeRetire'])
  const navigate = useNavigate()
  const notifyDestroyed = useDestroyedNotice()
  const queryClient = useQueryClient()
  const blockersOf = useBlockers()
  const provisions = useNodeProvisions()
  const inputId = useId()
  const [typed, setTyped] = useState('')
  const [steps, setSteps] = useState<Steps | null>(null)
  const [running, setRunning] = useState(false)
  const [outcome, setOutcome] = useState<Outcome | null>(null)
  const [drain, setDrain] = useState<NodeDrain | null>(null)
  // Set when the dialog closes, so no later step of the run is sent.
  const closed = useRef(false)

  // Outside the nodes keys: a refetch must not swap the plan under the typed name.
  const planKey = ['node-retire-plan', nodeId]
  const query = useQuery({
    queryKey: planKey,
    queryFn: ({ signal }) => loadRetirePlan(nodeId, signal),
    gcTime: 0,
    staleTime: Infinity,
    retry: false,
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
  })

  useEffect(() => {
    closed.current = false
    return () => {
      closed.current = true
    }
  }, [])

  useBlocker({
    // An ended session must still reach sign in, and a finished run may navigate.
    shouldBlockFn: ({ next }: { next: { pathname: string } }) =>
      !closed.current && next.pathname !== '/login',
    disabled: !running,
    enableBeforeUnload: false,
  })
  // Leaving halfway would hide whether the server still runs.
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

  const plan = typeof query.data === 'object' ? query.data : null
  const blockers = plan ? blockersOf(plan) : []
  const gone = !!plan?.server?.gone

  function refreshLists() {
    void queryClient.invalidateQueries({ queryKey: nodeKeys.all })
    void queryClient.invalidateQueries({ queryKey: nodeProvisionKeys.all })
    void queryClient.invalidateQueries({ queryKey: nodeProviderKeys.all })
  }

  function close() {
    closed.current = true
    onClose()
  }

  const outcomeText = (o: Outcome) => {
    if (o.kind === 'kept') {
      return gone
        ? t('nodeRetire:outcome.keptGone', { reason: o.reason })
        : t('nodeRetire:outcome.kept', { reason: o.reason })
    }
    return t(`nodeRetire:outcome.${o.kind}`, { reason: o.reason })
  }

  async function run(shown: RetirePlan) {
    const server = shown.server
    if (!server) return
    let step: Step = 'drain'
    let started = false
    const late = t('nodeRetire:stop.timeout')
    const mark = (next: Step, state: StepState) => {
      step = next
      setSteps((s) => ({ ...(s ?? WAITING), [next]: state }))
    }
    const tell = (kind: Outcome['kind'], reason: string) => {
      setOutcome({ kind, reason })
      // Nobody sees the dialog any more, so the result goes to a toast.
      if (closed.current) {
        toast.add({
          title: t('nodeRetire:unfinished', { name: shown.name }),
          description: outcomeText({ kind, reason }),
          type: 'warning',
        })
      }
    }
    const stop = (kind: Outcome['kind'], reason: string) => {
      mark(step, 'failed')
      tell(kind, reason)
    }
    const left = (): boolean => {
      if (closed.current) tell(started ? 'left' : 'leftEarly', '')
      return closed.current
    }
    const read = async (): Promise<RetirePlan | null> => {
      const next = await within(loadRetirePlan(nodeId), READ_LIMIT_MS, late)
      queryClient.setQueryData(planKey, next)
      return typeof next === 'object' ? next : null
    }

    setRunning(true)
    setOutcome(null)
    setDrain(null)
    setSteps(WAITING)
    try {
      const first = await read()
      if (left()) return
      if (!first || first.signature !== shown.signature) {
        setSteps(null)
        setTyped('')
        tell('changed', '')
        return
      }
      started = true

      if (first.schedulable || first.moves > 0) {
        mark('drain', 'running')
        const end = Date.now() + DRAIN_LIMIT_MS
        let d = await within(startNodeDrain(nodeId, ''), WRITE_LIMIT_MS, late)
        // Without the multi node runner the drain is done in the request and has no id.
        if (d.id) {
          setDrain(d)
          while (d.status === 'running') {
            if (d.progress?.state === 'stalled' || Date.now() >= end) {
              stop('kept', t('nodeRetire:stop.drainTime'))
              return
            }
            await sleep(NODE_DRAIN_POLL_MS)
            if (left()) return
            d = await within(fetchNodeDrain(d.id), READ_LIMIT_MS, late)
            setDrain(d)
          }
          if (d.status !== 'succeeded' || (d.blocked ?? []).length > 0) {
            stop(
              'kept',
              t('nodeRetire:stop.drain', {
                status: t(`drain.status.${d.status}`),
              }),
            )
            return
          }
        }
        mark('drain', 'done')
      } else {
        mark('drain', 'skipped')
      }
      if (left()) return

      mark('check', 'running')
      const now = await read()
      if (left()) return
      let why = ''
      if (!now) why = t('nodeRetire:stop.unchecked')
      else if (now.schedulable) why = t('nodeRetire:stop.reopened')
      else if (now.items.length > 0) {
        why = t('nodeRetire:stop.placed', { count: now.items.length })
      } else if (blockersOf(now).length > 0) {
        why = blockersOf(now).join('; ')
      } else if (!sameServer(server, now.server)) {
        why = t('nodeRetire:stop.otherServer')
      }
      if (why) {
        stop('kept', why)
        return
      }
      mark('check', 'done')

      if (server.gone) {
        mark('destroy', 'skipped')
      } else {
        mark('destroy', 'running')
        let status: string
        try {
          const res = await within(
            retireNodeProvision(server.provision_id, nodeId, server.server_id),
            WRITE_LIMIT_MS,
            late,
          )
          status = res.status
        } catch (err) {
          stop('unconfirmed', reasonOf(err))
          return
        }
        if (status === 'destroying') {
          stop('removing', '')
          return
        }
        if (status !== 'destroyed') {
          stop('unconfirmed', t('nodeRetire:stop.status', { status }))
          return
        }
        mark('destroy', 'done')
      }

      // A destroy removes the node record too, so a missing one is success.
      mark('remove', 'running')
      const isGone = () => within(nodeIsGone(nodeId), READ_LIMIT_MS, late)
      try {
        if (!(await isGone().catch(() => false))) {
          if (server.gone && left()) return
          await within(deleteNode(nodeId), WRITE_LIMIT_MS, late)
          if (!(await isGone())) {
            stop('record', t('nodeRetire:stop.stillListed'))
            return
          }
        }
      } catch (err) {
        stop('record', reasonOf(err))
        return
      }
      mark('remove', 'done')
      toast.add({
        title: t('nodeRetire:done', { name: shown.name }),
        type: 'success',
      })
      notifyDestroyed()
      if (!closed.current) {
        close()
        void navigate({ to: '/nodes' })
      }
    } catch (err) {
      stop('kept', reasonOf(err))
    } finally {
      setRunning(false)
      refreshLists()
    }
  }

  function checkAgain() {
    setSteps(null)
    setOutcome(null)
    setDrain(null)
    setTyped('')
    void query.refetch()
  }

  const stopped = !running && steps !== null
  // A removal already started is finished by a plain destroy, not by a new retire.
  const destroying = provisions.data?.find(
    (p) => p.node_id === nodeId && p.status === 'destroying',
  )
  const removing = running
    ? undefined
    : (destroying?.id ??
      (outcome?.kind === 'removing' ? plan?.server?.provision_id : undefined))
  const result: Outcome | null =
    outcome ?? (removing ? { kind: 'removing', reason: '' } : null)
  const canConfirm =
    !!plan && blockers.length === 0 && !running && !stopped && !query.isFetching

  return (
    <ModalShell
      open
      onOpenChange={(next) => {
        if (!next && !running) close()
      }}
      size="md"
      keepOpenOnOutsidePress
      title={t('nodeRetire:title', { name: plan?.name ?? nodeId })}
      subtitle={t('nodeRetire:description')}
      footerStatus={running ? t('nodeRetire:keepOpen') : undefined}
      footer={
        <>
          <Button
            type="button"
            variant="outline"
            disabled={running}
            onClick={close}
          >
            {running || stopped || removing
              ? t('nodeRetire:close')
              : t('drain.cancel')}
          </Button>
          {!removing && (stopped || (plan && blockers.length > 0)) ? (
            <Button
              type="button"
              variant="outline"
              disabled={query.isFetching}
              onClick={checkAgain}
            >
              {t('nodeRetire:checkAgain')}
            </Button>
          ) : null}
          {plan && !stopped && !removing ? (
            <Button
              type="button"
              variant="destructive"
              writeAction
              disabled={!canConfirm || typed !== plan.name}
              onClick={() => {
                void run(plan)
              }}
            >
              {running
                ? t('nodeRetire:running')
                : gone
                  ? t('nodeRetire:confirmGone')
                  : t('nodeRetire:confirm')}
            </Button>
          ) : null}
        </>
      }
    >
      <div className="space-y-4">
        {query.isPending ? (
          <p role="status" className="text-sm text-muted-foreground">
            {t('nodeRetire:loading')}
          </p>
        ) : null}
        {query.isError ? (
          <Alert variant="destructive">
            <TriangleAlertGlassIcon
              className="text-tone-warning"
              size="1.7em"
            />
            <AlertDescription>
              {t('nodeRetire:loadFailed', { reason: query.error.message })}
            </AlertDescription>
          </Alert>
        ) : null}
        {query.data === 'unsupported' ? (
          <p role="alert" className="text-sm text-tone-warning">
            {t('nodeRetire:unsupported')}
          </p>
        ) : null}
        {query.data === 'retired' ? (
          <p role="status" className="text-sm text-muted-foreground">
            {t('nodeRetire:alreadyRetired')}
          </p>
        ) : null}

        {plan ? <PlanSummary plan={plan} /> : null}

        {blockers.length > 0 && !running && !removing ? (
          <Alert variant="destructive">
            <TriangleAlertGlassIcon
              className="text-tone-warning"
              size="1.7em"
            />
            <AlertTitle>{t('nodeRetire:blockedTitle')}</AlertTitle>
            <AlertDescription>
              <ul className="list-disc space-y-0.5 pl-4">
                {blockers.map((b) => (
                  <li key={b} className="break-words">
                    {b}
                  </li>
                ))}
              </ul>
              {plan?.volumes.some((v) => v.moved_from) ? (
                <p>{t('nodeRetire:copiesHint')}</p>
              ) : null}
              {plan?.unverified ? <p>{t('nodeRetire:offlineHint')}</p> : null}
            </AlertDescription>
          </Alert>
        ) : null}

        {steps ? (
          <ol aria-label={t('nodeRetire:progressLabel')} className="space-y-1">
            {STEPS.map((s) => (
              <li
                key={s}
                aria-current={steps[s] === 'running' ? 'step' : undefined}
                className="flex items-center justify-between gap-2 text-sm"
              >
                <span>{t(`nodeRetire:step.${s}`)}</span>
                <span className="text-muted-foreground">
                  {t(`nodeRetire:state.${steps[s]}`)}
                </span>
              </li>
            ))}
          </ol>
        ) : null}
        {drain ? <NodeDrainProgress drain={drain} /> : null}

        {result ? (
          <Alert variant="destructive">
            <TriangleAlertGlassIcon
              className="text-tone-warning"
              size="1.7em"
            />
            <AlertDescription>{outcomeText(result)}</AlertDescription>
          </Alert>
        ) : null}
        {removing ? (
          <CheckDestroyAgain
            provisionId={removing}
            name={plan?.name ?? destroying?.name ?? nodeId}
            onDestroyed={() => {
              close()
              void navigate({ to: '/nodes' })
            }}
          />
        ) : null}

        {plan && blockers.length === 0 && !stopped && !removing ? (
          <div className="space-y-1.5">
            <Label htmlFor={inputId}>
              {t('nodeRetire:typeName', { name: plan.name })}
            </Label>
            <Input
              id={inputId}
              value={typed}
              disabled={running}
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
    </ModalShell>
  )
}

function PlanSummary({ plan }: { plan: RetirePlan }) {
  const { t } = useTranslation(['nodes', 'nodeRetire'])
  const s = plan.server
  return (
    <div className="space-y-3 text-sm">
      <section className="space-y-1">
        <h3 className="font-medium text-foreground">
          {t('nodeRetire:movesTitle')}
        </h3>
        {plan.items.length === 0 ? (
          <p className="text-muted-foreground">{t('drain.plan.empty')}</p>
        ) : (
          <ul className="max-h-40 space-y-0.5 overflow-y-auto">
            {plan.items.map((it) => (
              <li key={`${it.kind}/${it.name}`} className="break-words">
                <span className="font-mono">
                  {it.kind} {it.name}
                </span>
                <span className="text-muted-foreground">
                  {': '}
                  {it.target_node
                    ? t('drain.toNode', { node: it.target_node.name })
                    : it.reason}
                </span>
              </li>
            ))}
          </ul>
        )}
      </section>
      <section className="space-y-1">
        <h3 className="font-medium text-foreground">
          {t('nodeRetire:diskTitle')}
        </h3>
        {s?.gone ? null : plan.unverified ? (
          <p className="text-tone-warning">{t('nodeRetire:diskUnknown')}</p>
        ) : plan.containers.length + plan.volumes.length === 0 ? (
          <p className="text-muted-foreground">{t('nodeRetire:diskEmpty')}</p>
        ) : (
          <ul className="max-h-40 space-y-0.5 overflow-y-auto">
            {plan.containers.map((name) => (
              <li key={`c/${name}`} className="break-all">
                {t('nodeRetire:container', { name })}
              </li>
            ))}
            {plan.volumes.map((v) => (
              <li key={`v/${v.name}`} className="break-all">
                {v.size_bytes === undefined
                  ? t('nodeRetire:volumeUnknownSize', { name: v.name })
                  : t('nodeRetire:volume', {
                      name: v.name,
                      size: formatSize(v.size_bytes),
                    })}
              </li>
            ))}
          </ul>
        )}
        {plan.moves > 0 && plan.volumes.length > 0 ? (
          <p className="text-muted-foreground">{t('nodeRetire:copiesStay')}</p>
        ) : null}
        {s && !s.gone ? (
          <p className="text-muted-foreground">{t('nodeRetire:notListed')}</p>
        ) : null}
      </section>
      {s ? (
        <section className="space-y-1">
          <h3 className="font-medium text-foreground">
            {s.gone ? t('nodeRetire:goneTitle') : t('nodeRetire:serverTitle')}
          </h3>
          <p className="font-mono text-xs break-all">
            {t('nodeRetire:server', {
              provider: s.provider,
              name: s.name,
              address: s.ip_address,
              id: s.server_id,
              region: s.region,
            })}
          </p>
        </section>
      ) : null}
    </div>
  )
}

// ref: a8b4d32187ef
