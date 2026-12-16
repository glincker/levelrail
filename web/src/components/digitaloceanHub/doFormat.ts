import { useTranslation } from 'react-i18next'
import type { DoRule, DoRuleTarget, DoRecord } from '@/queries/digitaloceanHub'
import type { HubT } from '@/components/hubWrite/HubWriteFlow'

// The namespace is left out of the typed resources (see the Hetzner hub), so keys are plain strings.
export function useDoT(): HubT {
  const { t } = useTranslation('digitaloceanHub' as never)
  // The cast stops the typed t() from hitting the compiler depth limit.
  // eslint-disable-next-line @typescript-eslint/no-unnecessary-type-assertion
  return t as unknown as HubT
}

export const DIFF_LIST =
  'grid grid-cols-[auto_1fr] gap-x-3 gap-y-1 rounded-lg bg-muted p-3 text-xs'

export function targetText(t: DoRuleTarget | undefined, anyone: string) {
  if (!t) return anyone
  const parts = [
    ...(t.addresses ?? []),
    ...(t.tags ?? []).map((x) => `tag:${x}`),
    ...(t.droplet_ids ?? []).map((x) => `droplet:${x}`),
    ...(t.load_balancer_uids ?? []).map((x) => `lb:${x}`),
    ...(t.kubernetes_ids ?? []).map((x) => `k8s:${x}`),
  ]
  return parts.length > 0 ? parts.join(', ') : anyone
}

export function ruleText(
  r: DoRule,
  direction: 'inbound' | 'outbound',
  t: HubT,
): string {
  const peers = direction === 'inbound' ? r.sources : r.destinations
  const port = r.ports && r.ports !== '0' ? `:${r.ports}` : ''
  return `${t(direction === 'inbound' ? 'rules.in' : 'rules.out')} ${r.protocol}${port} ${targetText(peers, t('rules.anyone'))}`
}

export const toInt = (v: string): number | undefined => {
  const s = v.trim()
  if (s === '') return undefined
  const n = Number(s)
  return Number.isInteger(n) ? n : undefined
}

export const recordFromItem = (
  id: string,
  name: string,
  a: Record<string, string> | null,
): DoRecord => ({
  id,
  name,
  type: a?.type ?? 'A',
  data: a?.data ?? '',
  ttl: toInt(a?.ttl ?? ''),
  priority: toInt(a?.priority ?? ''),
  port: toInt(a?.port ?? ''),
  weight: toInt(a?.weight ?? ''),
  flags: toInt(a?.flags ?? ''),
  tag: a?.tag,
})

// Comma or space separated, empty parts dropped, duplicates kept once.
export const splitList = (text: string): string[] => [
  ...new Set(text.split(/[\s,]+/).filter(Boolean)),
]

// ref: 3ec2daf36d76
