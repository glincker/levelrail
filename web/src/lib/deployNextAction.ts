import { recommendDeployAction } from './deployRecommendedAction'
import type { DeployStage } from './deployStages'

export type NextActionKind =
  | 'logs'
  | 'rollback'
  | 'registry'
  | 'ratelimit'
  | 'disk'
  | 'swap'
  | 'fix'
  | 'retry'
  | 'port'
  | 'license'

export interface NextActionInput {
  stageKey: DeployStage['key']
  // Server failure code, or the client log-rule id when the server gave none.
  causeId?: string
  hasLastGood: boolean
  // The page already shows a likely cause and fix for this failure.
  hasFix?: boolean
  // The failure names the port the app really listens on.
  portMismatch?: boolean
  // The deploy policy refused the image's package licenses.
  licenseBlocked?: boolean
  // The caller may run a cleanup (root only).
  canFreeDisk?: boolean
  // The swap fix can be applied and the build ran on this server.
  swapAvailable?: boolean
}

const REGISTRY_CODES = new Set([
  'registry_auth_failed',
  'image_pull_failed',
  'registry-auth',
  'npm-registry-auth',
])
const DISK_CODES = new Set(['disk_full', 'disk-space'])
// Client log rules for a start-up crash have no server code.
const RUNTIME_RULES = new Set([
  'health-check-timeout',
  'oom-killed',
  'port-mismatch',
])

// Deploy detail wants one primary step: registry credentials first, then the
// shared history-row rule, with an unclassified failure falling back to retry.
export function recommendNextAction(input: NextActionInput): NextActionKind {
  const id = input.causeId ?? ''
  if (input.licenseBlocked) return 'license'
  if (input.portMismatch) return 'port'
  if (REGISTRY_CODES.has(id)) return 'registry'
  if (id === 'registry_rate_limited') return 'ratelimit'
  if (DISK_CODES.has(id) && input.canFreeDisk) return 'disk'
  if (id === 'build_out_of_memory' && input.swapAvailable) return 'swap'
  const runtime = RUNTIME_RULES.has(id) || input.stageKey === 'health-check'
  const shared = recommendDeployAction({
    code: id,
    failingStep: input.stageKey === 'build' ? 'build' : undefined,
    hasLastGood: input.hasLastGood,
  })
  if (shared === 'buildLog') return 'logs'
  if (shared === 'rollback') return 'rollback'
  if (runtime && input.hasLastGood && !isServerCode(id)) return 'rollback'
  return input.hasFix ? 'fix' : 'retry'
}

function isServerCode(id: string): boolean {
  return id.includes('_')
}

// ref: ed6e1955d2e3
