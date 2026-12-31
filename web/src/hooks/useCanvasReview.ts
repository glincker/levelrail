import { HeldError } from '../lib/heldAction'
import { useCallback, useMemo, useRef, useState } from 'react'
import { useQueries, useQueryClient } from '@tanstack/react-query'
import {
  useApplyIac,
  usePlanIac,
  type IacApplyResult,
  type IacPlan,
} from '../queries/iac'
import {
  appConnectionKeys,
  appConnectionsQueryOptions,
  createAppConnection,
  deleteAppConnection,
  type AppConnection,
} from '../queries/appConnections'
import { canvasDraftKeys } from '../queries/canvasDraft'
import { projectTopologyKeys } from '../queries/projectTopology'
import {
  appDetailQueryOptions,
  appKeys,
  deleteApp,
  restartApp,
} from '../queries/apps'
import {
  applyTriggerDeployResult,
  isPendingApproval,
  triggerDeploy,
} from '../queries/deploys'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { useAbilities } from './useAbilities'
import { editAppDomains } from '../queries/appEnvironmentDomains'
import { databaseKeys, deleteDatabase } from '../queries/databases'
import { serviceTemplatesQueryOptions } from '../queries/serviceTemplates'
import { installCanvasTemplate, setAppEnvVar } from '../lib/canvasWire'
import { isStepUpRequired } from '../queries/envProtection'
import { useStepUpGate } from './useStepUpGate'
import {
  disconnectApps,
  draftFiles,
  draftPorts,
  hasPlanOps,
  removalSteps,
  resolveConnectionSteps,
  serviceRefTargets,
  serviceRefUrl,
  type DraftOp,
  type RemovalStep,
} from '../lib/canvasDraft'
import {
  runConnectionSteps,
  runRemovalSteps,
  unqueuedDeletes,
  unqueuedRemovals,
  type RemovalResult,
  type StepResult,
} from '../lib/canvasApply'

export interface CanvasOutcome {
  iac: IacApplyResult | null
  steps: StepResult[]
  removals: RemovalResult[]
  ok: boolean
}

// What a queued removal takes with it, read from live data before apply.
export interface RemovalPreview {
  step: RemovalStep
  hasData: boolean
  volumes: number
  domains: number
  loading: boolean
}

export class PlanGuardError extends Error {
  readonly items: string[]
  constructor(items: string[]) {
    super('plan_guard')
    this.name = 'PlanGuardError'
    this.items = items
  }
}

// Owns the review and apply round trips. Nothing here runs until the caller
// invokes review() or apply(), so the draft stays client-side until then.
export function useCanvasReview(
  projectId: string,
  projectName: string,
  ops: readonly DraftOp[],
) {
  const queryClient = useQueryClient()
  const t = useUntypedNamespaceT('canvas')
  const { can } = useAbilities()
  const planIac = usePlanIac()
  const applyIac = useApplyIac()
  const [open, setOpen] = useState(false)
  const [plan, setPlan] = useState<IacPlan | null>(null)
  const [outcome, setOutcome] = useState<CanvasOutcome | null>(null)
  const [applying, setApplying] = useState(false)

  const removals = useMemo(() => removalSteps(ops), [ops])
  const reviewed = useRef<RemovalStep[]>([])
  const [guardError, setGuardError] = useState<PlanGuardError | null>(null)
  const waiting = useRef<((e: unknown) => void) | null>(null)
  const gate = useStepUpGate(
    useCallback((e: unknown) => waiting.current?.(e), []),
  )
  const removedApps = useMemo(
    () => removals.filter((r) => r.kind === 'app').map((r) => r.name),
    [removals],
  )
  const details = useQueries({
    queries: removedApps.map((name) => ({
      ...appDetailQueryOptions(name),
      enabled: open,
    })),
  })
  const previews: RemovalPreview[] = removals.map((step) => {
    const i = removedApps.indexOf(step.name)
    const q = step.kind === 'app' ? details[i] : undefined
    const volumes = q?.data?.volumes?.length ?? 0
    return {
      step,
      volumes,
      domains: q?.data?.domains?.length ?? 0,
      hasData: step.kind === 'database' || volumes > 0,
      loading: q?.isLoading ?? false,
    }
  })

  // Runs a delete and, if the API asks for step-up, waits for the dialog.
  function gated(name: string, run: () => Promise<unknown>): Promise<void> {
    return new Promise((resolve, reject) => {
      waiting.current = reject
      const attempt = async () => {
        try {
          await run()
          resolve()
        } catch (e) {
          if (isStepUpRequired(e)) throw e
          reject(e instanceof Error ? e : new Error(String(e)))
        }
      }
      void gate.guard({ action: 'manage', app: name }, attempt, name)
    })
  }

  function cancelStepUp() {
    gate.cancel()
    waiting.current?.(new Error('step_up_cancelled'))
  }

  const apps = useMemo(() => disconnectApps(ops), [ops])
  const lookups = useQueries({
    queries: apps.map((app) => ({
      ...appConnectionsQueryOptions(app),
      enabled: open,
    })),
    combine: (results) => ({
      data: results.map((q) => q.data),
      loading: results.some((q) => q.isLoading),
    }),
  })
  // Live targets of an app to app wire: their port comes from the app itself.
  const liveTargets = useMemo(() => {
    const drafted = draftPorts(ops)
    return serviceRefTargets(ops).filter((n) => !(n in drafted))
  }, [ops])
  const targetDetails = useQueries({
    queries: liveTargets.map((name) => ({
      ...appDetailQueryOptions(name),
      enabled: open,
    })),
    combine: (results) => ({
      data: results.map((q) => q.data),
      loading: results.some((q) => q.isLoading),
    }),
  })
  const lookupsLoading = lookups.loading || targetDetails.loading
  const resolved = useMemo(() => {
    const live: Record<string, readonly AppConnection[]> = {}
    apps.forEach((app, i) => {
      live[app] = lookups.data[i] ?? []
    })
    const ports = { ...draftPorts(ops) }
    liveTargets.forEach((name, i) => {
      const port = targetDetails.data[i]?.port
      if (port) ports[name] = port
    })
    return resolveConnectionSteps(ops, live, ports)
  }, [apps, lookups, ops, liveTargets, targetDetails])

  const files = useMemo(() => draftFiles(ops, projectName), [ops, projectName])

  function review() {
    setOpen(true)
    setOutcome(null)
    setPlan(null)
    setGuardError(null)
    reviewed.current = removals
    planIac.reset()
    if (hasPlanOps(ops)) {
      planIac.mutate({ files }, { onSuccess: setPlan })
    }
  }

  function close() {
    setOpen(false)
    setOutcome(null)
    setGuardError(null)
    planIac.reset()
  }

  async function apply(): Promise<CanvasOutcome> {
    setApplying(true)
    try {
      // Refuse before anything runs when the plan or the removal list is not what was reviewed.
      const extra = [
        ...(plan ? unqueuedDeletes(plan, removals) : []),
        ...unqueuedRemovals(removals, reviewed.current).map(
          (r) => `${r.kind}/${r.name}`,
        ),
        ...unqueuedRemovals(reviewed.current, removals).map(
          (r) => `${r.kind}/${r.name}`,
        ),
      ]
      if (extra.length > 0) {
        const err = new PlanGuardError(extra)
        setGuardError(err)
        throw err
      }
      let iac: IacApplyResult | null = null
      if (hasPlanOps(ops)) {
        iac = await applyIac.mutateAsync({
          files,
          expected_plan_hash: plan?.hash,
        })
      }
      const iacClean = !iac || (iac.failed === 0 && iac.skipped === 0)
      const steps = iacClean
        ? await runConnectionSteps(resolved.steps, {
            // Abilities are checked again here; the server stays the authority.
            restart: async (app) => {
              if (!can('deploy')) throw new Error(t('review.steps.noAbility'))
              const updated = await restartApp(app)
              queryClient.setQueryData(appKeys.detail(updated.name), updated)
            },
            redeploy: async (app) => {
              if (!can('deploy')) throw new Error(t('review.steps.noAbility'))
              // Always read the live image so a newer deploy is never replaced by a cached one.
              const detail = await queryClient.fetchQuery({
                ...appDetailQueryOptions(app),
                staleTime: 0,
              })
              const result = await triggerDeploy(app, { image: detail.image })
              applyTriggerDeployResult(queryClient, app, result)
              return isPendingApproval(result) ? 'pending' : 'applied'
            },
            connect: async (app, database, envVar) => {
              await createAppConnection(app, {
                database,
                envVar: envVar || undefined,
              })
            },
            disconnect: (app, envVar) => deleteAppConnection(app, envVar),
            template: async (name, templateId) => {
              const list = await queryClient.fetchQuery(
                serviceTemplatesQueryOptions(),
              )
              const installable = list.find(
                (x) => x.id === templateId,
              )?.installable
              await installCanvasTemplate(templateId, name, !!installable)
            },
            domain: async (app, host, fromApp) => {
              if (!fromApp) {
                await editAppDomains(app, { add: [host] })
                return
              }
              await editAppDomains(fromApp, { remove: [host] })
              try {
                await editAppDomains(app, { add: [host] })
              } catch (e) {
                // Puts a moved host back where it was.
                await editAppDomains(fromApp, { add: [host] }).catch(() => {})
                throw e
              }
            },
            serviceRef: (app, envVar, target, port) =>
              setAppEnvVar(app, envVar, serviceRefUrl(target, port)),
          })
        : resolved.steps.map((step) => ({ step, status: 'skipped' as const }))
      const stepsClean = steps.every(
        (s) => s.status === 'applied' || s.status === 'pending',
      )
      const removed =
        iacClean && stepsClean
          ? await runRemovalSteps(removals, {
              removeApp: (name) =>
                gated(name, async () => {
                  const result = await deleteApp(name)
                  if (result.pendingApproval) throw new HeldError()
                  return result
                }),
              removeDatabase: (name) =>
                gated(name, () => deleteDatabase({ name })),
            })
          : removals.map((step) => ({ step, status: 'skipped' as const }))
      const result: CanvasOutcome = {
        iac,
        steps,
        removals: removed,
        ok:
          iacClean &&
          stepsClean &&
          removed.every((r) => r.status === 'applied'),
      }
      setOutcome(result)
      return result
    } finally {
      setApplying(false)
      void queryClient.invalidateQueries({
        queryKey: projectTopologyKeys.detail(projectId),
      })
      void queryClient.invalidateQueries({
        queryKey: canvasDraftKeys.project(projectId),
      })
      void queryClient.invalidateQueries({ queryKey: appConnectionKeys.all })
      void queryClient.invalidateQueries({ queryKey: appKeys.all })
      if (removals.length > 0) {
        void queryClient.invalidateQueries({ queryKey: appKeys.all })
        void queryClient.invalidateQueries({ queryKey: databaseKeys.all })
      }
    }
  }

  return {
    open,
    plan,
    planError: planIac.error,
    planning: planIac.isPending,
    applyError: applyIac.error,
    guardError,
    removals: previews,
    stepUp: {
      scope: gate.pending?.scope ?? null,
      onVerified: gate.onVerified,
      cancel: cancelStepUp,
    },
    applying,
    outcome,
    resolved,
    lookupsLoading,
    review,
    close,
    apply,
  }
}
