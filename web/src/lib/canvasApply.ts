import type { ConnectionStep, RemovalStep } from './canvasDraft'
import type { IacPlan } from '../queries/iac'

export interface StepResult {
  step: ConnectionStep
  // pending: the server accepted it as an approval request, nothing ran yet.
  status: 'applied' | 'failed' | 'skipped' | 'pending'
  error?: string
}

export interface StepRunner {
  restart: (app: string) => Promise<void>
  redeploy: (app: string) => Promise<'applied' | 'pending'>
  connect: (app: string, database: string, envVar: string) => Promise<void>
  disconnect: (app: string, envVar: string) => Promise<void>
  template: (name: string, templateId: string) => Promise<void>
  domain: (app: string, host: string, fromApp?: string) => Promise<void>
  serviceRef: (
    app: string,
    envVar: string,
    target: string,
    port: number | null,
  ) => Promise<void>
}

// Stops at the first failure and marks the rest skipped, like the plan apply does.
export async function runConnectionSteps(
  steps: readonly ConnectionStep[],
  runner: StepRunner,
): Promise<StepResult[]> {
  const out: StepResult[] = []
  let failed = false
  for (const step of steps) {
    if (failed) {
      out.push({ step, status: 'skipped' })
      continue
    }
    try {
      if (step.kind === 'restart') {
        await runner.restart(step.app)
      } else if (step.kind === 'redeploy') {
        const outcome = await runner.redeploy(step.app)
        out.push({ step, status: outcome })
        continue
      } else if (step.kind === 'connect') {
        await runner.connect(step.app, step.database, step.envVar)
      } else if (step.kind === 'template') {
        await runner.template(step.name, step.templateId)
      } else if (step.kind === 'domain') {
        await runner.domain(step.app, step.host, step.fromApp)
      } else if (step.kind === 'service-ref') {
        await runner.serviceRef(step.app, step.envVar, step.target, step.port)
      } else {
        await runner.disconnect(step.app, step.envVar)
      }
      out.push({ step, status: 'applied' })
    } catch (e) {
      failed = true
      out.push({
        step,
        status: 'failed',
        error: e instanceof Error ? e.message : String(e),
      })
    }
  }
  return out
}

export interface RemovalResult {
  step: RemovalStep
  status: 'applied' | 'failed' | 'skipped'
  error?: string
}

export interface RemovalRunner {
  removeApp: (name: string) => Promise<void>
  removeDatabase: (name: string) => Promise<void>
}

// Apps go first so a database is never removed while a removed app still binds it.
export async function runRemovalSteps(
  steps: readonly RemovalStep[],
  runner: RemovalRunner,
): Promise<RemovalResult[]> {
  const out: RemovalResult[] = []
  let failed = false
  for (const step of steps) {
    if (failed) {
      out.push({ step, status: 'skipped' })
      continue
    }
    try {
      if (step.kind === 'app') await runner.removeApp(step.name)
      else await runner.removeDatabase(step.name)
      out.push({ step, status: 'applied' })
    } catch (e) {
      failed = true
      out.push({
        step,
        status: 'failed',
        error: e instanceof Error ? e.message : String(e),
      })
    }
  }
  return out
}

// Deletes in a plan that no queued removal asked for. Canvas never sets prune,
// so any delete here means the plan is not the one the user reviewed.
export function unqueuedDeletes(
  plan: IacPlan,
  queued: readonly RemovalStep[],
): string[] {
  const kinds: Record<RemovalStep['kind'], string> = {
    app: 'App',
    database: 'Database',
  }
  return plan.changes
    .filter(
      (c) =>
        c.action === 'delete' &&
        !queued.some((q) => kinds[q.kind] === c.kind && q.name === c.name),
    )
    .map((c) => `${c.kind}/${c.name}`)
}

// Every executed removal must be one the user queued, by exact name and kind.
export function unqueuedRemovals(
  steps: readonly RemovalStep[],
  queued: readonly RemovalStep[],
): RemovalStep[] {
  return steps.filter(
    (s) => !queued.some((q) => q.kind === s.kind && q.name === s.name),
  )
}
