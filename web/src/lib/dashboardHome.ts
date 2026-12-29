import type { Tone } from '@/components/kit'
import type { ActionSpec, SuggestionSpec } from './fleetSuggestions'
import type { Deployment } from '../types/deployment'
import { isOpen, type SetupGuide, type SetupGuideStepId } from './setupGuide'

export type DayPeriod = 'morning' | 'afternoon' | 'evening' | 'night'

export function dayPeriod(hour: number): DayPeriod {
  if (hour >= 5 && hour < 12) return 'morning'
  if (hour >= 12 && hour < 17) return 'afternoon'
  if (hour >= 17 && hour < 22) return 'evening'
  return 'night'
}

export interface AttentionStep {
  id: string
  source: 'attention'
  tone: Tone
  title: string
  detail: string
  groupKey?: string
  actionLabel: string
  spec: ActionSpec
}

// Several attention steps with one root cause, shown as one row.
export interface StepGroup {
  id: string
  source: 'group'
  groupKey: string
  tone: Tone
  detail: string
  items: AttentionStep[]
}

export type NextStep =
  | AttentionStep
  | StepGroup
  | {
      id: string
      source: 'setup'
      stepId: SetupGuideStepId
      inProgress: boolean
      href: string
    }

const TONE_RANK: Record<Tone, number> = {
  danger: 0,
  warning: 1,
  info: 2,
  success: 3,
  accent: 4,
  neutral: 5,
}

/** groupAttention folds steps that share a groupKey into one group, keeping first-seen order. */
export function groupAttention(steps: AttentionStep[]): NextStep[] {
  const byKey = new Map<string, AttentionStep[]>()
  for (const s of steps) {
    if (!s.groupKey) continue
    byKey.set(s.groupKey, [...(byKey.get(s.groupKey) ?? []), s])
  }
  const out: NextStep[] = []
  const emitted = new Set<string>()
  for (const s of steps) {
    const members = s.groupKey ? byKey.get(s.groupKey) : undefined
    if (!s.groupKey || !members || members.length < 2) {
      out.push(s)
      continue
    }
    if (emitted.has(s.groupKey)) continue
    emitted.add(s.groupKey)
    const tone = members.reduce<Tone>(
      (worst, m) => (TONE_RANK[m.tone] < TONE_RANK[worst] ? m.tone : worst),
      s.tone,
    )
    out.push({
      id: `group:${s.groupKey}`,
      source: 'group',
      groupKey: s.groupKey,
      tone,
      detail: s.detail,
      items: members,
    })
  }
  return out
}

/** buildNextSteps lists incidents first (one action each), then open setup steps, capped at limit. */
export function buildNextSteps(input: {
  specs: SuggestionSpec[]
  guide: SetupGuide | undefined
  limit: number
}): NextStep[] {
  const attention: AttentionStep[] = []
  for (const s of input.specs) {
    const action = s.actions.find((a) => a.primary) ?? s.actions[0]
    if (!action) continue
    attention.push({
      id: s.id,
      source: 'attention',
      tone: s.tone,
      title: s.title,
      detail: s.detail,
      groupKey: s.groupKey,
      actionLabel: action.label,
      spec: action.spec,
    })
  }
  const out: NextStep[] = groupAttention(attention)
  const guide = input.guide
  if (guide && !guide.hidden && !guide.complete) {
    const open = guide.steps.filter(isOpen)
    const required = open.filter((s) => !s.optional)
    const optional = open.filter((s) => s.optional)
    const ordered = [...required, ...optional].sort((a, b) =>
      a.id === guide.next_step ? -1 : b.id === guide.next_step ? 1 : 0,
    )
    for (const s of ordered) {
      if (s.blocked_by && s.blocked_by.length > 0) continue
      out.push({
        id: `setup:${s.id}`,
        source: 'setup',
        stepId: s.id,
        inProgress: s.state === 'in_progress',
        href: s.href,
      })
    }
  }
  return out.slice(0, input.limit)
}

export type DeployRowStatus =
  | 'succeeded'
  | 'failed'
  | 'running'
  | 'held'
  | 'awaiting_approval'
  | 'superseded'
  | 'queued'
  | 'canceled'
  | 'pending'
  | 'refused'
  | 'rolled_back'

function rowStatus(d: Deployment): DeployRowStatus {
  if (d.status === 'building') return 'running'
  if (d.status === 'ready') return 'succeeded'
  // A deploy waiting for an offline server reads differently from a queue.
  if (d.status === 'queued' && d.reason_code.startsWith('NodeOffline'))
    return 'pending'
  return d.status
}

export interface DeployRow {
  id: string
  app: string
  at: string
  status: DeployRowStatus
  detail: string
  image: string
}

/** deployRows maps deployments (already newest first) to the dashboard timeline rows. */
export function deployRows(items: Deployment[]): DeployRow[] {
  return items.map((d) => {
    const sha = d.commit_sha ? d.commit_sha.slice(0, 7) : ''
    const detail = [d.branch, sha].filter(Boolean).join(' @ ')
    return {
      id: d.id,
      app: d.app,
      at: d.finished_at ?? d.started_at,
      status: rowStatus(d),
      detail: detail || d.trigger,
      image: d.image,
    }
  })
}

/** causeCount counts distinct root causes: items sharing a failure class are one cause. */
export function causeCount(
  items: { id: string; copy?: { code?: string } }[],
): number {
  return new Set(
    items.map((i) => (i.copy?.code ? `copy:${i.copy.code}` : i.id)),
  ).size
}
