import type { Query, QueryClient } from '@tanstack/react-query'
import { resetPageBundle } from '../lib/pageBundle'

// Literal keys keep the list query modules out of the shell chunk; the test pins them to the real key factories.
export const CHANGE_TOPIC_KEYS = {
  apps: [
    ['apps', 'list'],
    ['apps', 'pages'],
    ['apps', 'summary'],
    // App state moves topology, compose members and load balancer health too.
    ['project-topology'],
    ['compose', 'stack'],
    ['loadbalancers'],
  ],
  loadbalancers: [['loadbalancers'], ['apps', 'detail']],
  scheduled_tasks: [['apps', 'detail']],
  compose: [['compose'], ['apps', 'summary']],
  nodes: [['nodes', 'list']],
  domains: [['domains'], ['maintenance', 'domains']],
  databases: [['databases', 'list']],
  incidents: [['incidents']],
  alerts: [],
  deploys: [
    ['deploys'],
    ['deploy-approvals'],
    ['attention-feed'],
    ['apps', 'detail'],
    // Only the deploy lists with no stream of their own.
    ['deployments', 'app-actions'],
    ['deployments', 'project-board'],
  ],
  builds: [['build-queue'], ['builds'], ['build-runners', 'farm']],
  pipelines: [['pipeline-overview'], ['apps', 'detail']],
  backups: [['backups'], ['backup-copies'], ['databases']],
  inbox: [
    ['inbox'],
    ['attention-feed'],
    ['device-auth-requests'],
    ['auth', 'sign-in-requests'],
    // Every new alert history row nudges the inbox.
    ['alert-noise', 'history'],
  ],
  certificates: [['certificates'], ['domains']],
} as const satisfies Record<string, readonly (readonly string[])[]>

export type ChangeTopic = keyof typeof CHANGE_TOPIC_KEYS

export function isChangeTopic(v: unknown): v is ChangeTopic {
  return typeof v === 'string' && Object.hasOwn(CHANGE_TOPIC_KEYS, v)
}

// Alert rules live under each app's detail key, so they match by shape.
export function isAlertRuleQuery(q: Query): boolean {
  const k = q.queryKey
  return k[0] === 'apps' && k[1] === 'detail' && k[3] === 'alerts'
}

// Client side floor between two refetches of one topic, so a busy write period cannot
// become a sustained burst per tab. A nudge inside the gap runs once when it ends.
export function resolveTopicGapMs(
  env: Record<string, unknown> = import.meta.env,
): number {
  const raw = Number(env.VITE_CHANGE_TOPIC_GAP_MS)
  return Number.isFinite(raw) && raw >= 0 ? raw : 1_000
}

interface TopicThrottle {
  last: number
  timer: ReturnType<typeof setTimeout> | null
}
const throttles = new WeakMap<QueryClient, Map<ChangeTopic, TopicThrottle>>()

export function invalidateChangeTopic(
  qc: QueryClient,
  topic: ChangeTopic,
): void {
  // A change made elsewhere makes a held bundle entry stale before its window ends.
  resetPageBundle()
  let perTopic = throttles.get(qc)
  if (!perTopic) {
    perTopic = new Map<ChangeTopic, TopicThrottle>()
    throttles.set(qc, perTopic)
  }
  const state = perTopic.get(topic) ?? { last: -Infinity, timer: null }
  perTopic.set(topic, state)
  if (state.timer) return
  const wait = state.last + resolveTopicGapMs() - Date.now()
  if (wait > 0) {
    state.timer = setTimeout(() => {
      state.timer = null
      state.last = Date.now()
      invalidateTopicNow(qc, topic)
    }, wait)
    return
  }
  state.last = Date.now()
  invalidateTopicNow(qc, topic)
}

function invalidateTopicNow(qc: QueryClient, topic: ChangeTopic): void {
  for (const key of CHANGE_TOPIC_KEYS[topic]) {
    void qc.invalidateQueries({ queryKey: key })
  }
  if (topic === 'alerts') {
    void qc.invalidateQueries({ predicate: isAlertRuleQuery })
  }
}
