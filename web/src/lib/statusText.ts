import { translateShared } from './activeLocale'

// Status labels stay English in the data because other code compares them;
// call this only where one is rendered.
const KEYS: Record<string, string> = {
  Healthy: 'healthy',
  'Attention needed': 'attentionNeeded',
  Reconciling: 'reconciling',
  Stopped: 'stopped',
  'Not deployed': 'notDeployed',
  'No status yet': 'noStatus',
  'Node offline': 'nodeOffline',
  Asleep: 'asleep',
  'Starting up': 'startingUp',
  'Waiting for first status': 'waitingStatus',
  'Restart to apply changes': 'restartToApply',
  'Running, last deploy failed': 'lastDeployFailed',
  Deploying: 'deploying',
}

const PHASES: Record<string, string> = {
  'building image': 'build',
  'rolling out': 'rollout',
  'checking health': 'health',
  'switching traffic': 'cutover',
  'cleaning up': 'cleanup',
}

const DEPLOYING_PREFIX = 'Deploying: '

export function statusText(label: string): string {
  if (label.startsWith(DEPLOYING_PREFIX)) {
    const words = label.slice(DEPLOYING_PREFIX.length)
    const phase = PHASES[words]
    return translateShared(
      'statusText:deployingPhase',
      'Deploying: {{phase}}',
      {
        phase: phase
          ? translateShared(`statusText:phase.${phase}`, words)
          : words,
      },
    )
  }
  const key = KEYS[label]
  return key ? translateShared(`statusText:${key}`, label) : label
}
