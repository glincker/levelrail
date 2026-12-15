export type RecommendedDeployAction = 'rollback' | 'buildLog' | 'retry' | 'logs'

const BUILD_CODES = new Set([
  'dockerfile_error',
  'dependency_install_failed',
  'compile_error',
  'build_step_failed',
  'build_config_error',
  'build_out_of_memory',
  'build_timeout',
  'lockfile_out_of_sync',
  'build_engine_unsupported',
])
const RUNTIME_CODES = new Set([
  'port_not_listening',
  'health_check_failed',
  'container_crashed',
  'oom_killed',
])
const TRANSIENT_CODES = new Set([
  'image_pull_failed',
  'registry_rate_limited',
  'registry_push_failed',
  'docker_unreachable',
])

// Picks the one next step from the failure code the API already classified.
export function recommendDeployAction(input: {
  code?: string
  failingStep?: string
  hasLastGood: boolean
}): RecommendedDeployAction {
  const code = input.code ?? ''
  if (BUILD_CODES.has(code) || (!code && input.failingStep === 'build')) {
    return 'buildLog'
  }
  if (RUNTIME_CODES.has(code) && input.hasLastGood) return 'rollback'
  if (TRANSIENT_CODES.has(code)) return 'retry'
  return 'logs'
}

// ref: cc17e9420556
