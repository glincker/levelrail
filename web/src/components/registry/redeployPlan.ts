// The rules of cmd/levelrail-cli/registry_credentials_redeploy.go.
import { ApiError } from '../../lib/apiError'
import { apiRequest } from '../../lib/apiRequest'
import { fetchApp } from '../../queries/apps'
import type { DeployAttempt } from '../../types/deployAttempt'

// Single-deploy endpoint only fields.
type LatestDeploy = DeployAttempt & {
  registry_pull_denied?: boolean
  phase?: string
}

export type ListedReason = 'unproven' | 'wrongTag' | 'build' | 'unchecked'

export interface PlannedRedeploy {
  app: string
  attemptId: string
  image: string
  currentImage: string
}

export interface ListedApp {
  app: string
  reason: ListedReason
}

export interface RedeployPlan {
  redeploy: PlannedRedeploy[]
  listed: ListedApp[]
}

async function latestFailure(app: string): Promise<LatestDeploy | null> {
  let deploy: LatestDeploy
  try {
    deploy = await apiRequest<LatestDeploy>(
      `/api/v1/apps/${encodeURIComponent(app)}/deploys/latest`,
      { fallbackMessage: 'load deploy failed' },
    )
  } catch (err) {
    if (err instanceof ApiError && err.status === 404) return null
    throw err
  }
  const failed = deploy.outcome === 'failed' || deploy.outcome === 'refused'
  return deploy.failure && failed ? deploy : null
}

async function classify(app: string, plan: RedeployPlan): Promise<void> {
  const deploy = await latestFailure(app)
  const code = deploy?.failure?.code
  if (code === 'image_pull_failed') {
    plan.listed.push({ app, reason: 'wrongTag' })
  }
  if (!deploy || code !== 'registry_auth_failed') return
  // The code also matches app log text; only the server's pull flag counts.
  if (deploy.registry_pull_denied !== true) {
    plan.listed.push({ app, reason: 'unproven' })
    return
  }
  // A failed build never produced its image, so only a rebuild helps.
  const status = deploy.phase || deploy.status
  if (!deploy.image || (status !== 'succeeded' && deploy.source !== 'image')) {
    plan.listed.push({ app, reason: 'build' })
    return
  }
  const current = await fetchApp(app)
  plan.redeploy.push({
    app,
    attemptId: deploy.id,
    image: deploy.image,
    currentImage: current.image,
  })
}

export async function buildRedeployPlan(apps: string[]): Promise<RedeployPlan> {
  const plan: RedeployPlan = { redeploy: [], listed: [] }
  for (const app of apps) {
    try {
      await classify(app, plan)
    } catch {
      plan.listed.push({ app, reason: 'unchecked' })
    }
  }
  return plan
}

/** False when the app moved on since the plan was shown. */
export async function stillAsPlanned(p: PlannedRedeploy): Promise<boolean> {
  const plan: RedeployPlan = { redeploy: [], listed: [] }
  await classify(p.app, plan)
  const now = plan.redeploy[0]
  return now?.attemptId === p.attemptId && now.currentImage === p.currentImage
}

// ref: 34c97c4d5eb0
