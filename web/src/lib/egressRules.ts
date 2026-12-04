import type { EgressAllowRule } from '../queries/appEgress'

const MAX_PORT = 65535

export function formatEgressPorts(rule: EgressAllowRule): string {
  return rule.port_end
    ? `${String(rule.port)}-${String(rule.port_end)}`
    : String(rule.port)
}

export function egressRuleKey(rule: EgressAllowRule): string {
  return `${rule.host}:${formatEgressPorts(rule)}`
}

// Rules saved elsewhere since the form last looked; ones the user removed stay removed.
export function addedEgressRules(
  seen: ReadonlySet<string>,
  allow: EgressAllowRule[],
): EgressAllowRule[] {
  return allow.filter((r) => !seen.has(egressRuleKey(r)))
}

// Accepts "443" or "8000-8100". The range span limit is a live server setting, so the server checks it.
export function parseEgressPorts(
  spec: string,
): { port: number; port_end?: number } | null {
  const match = /^\s*(\d{1,5})\s*(?:-\s*(\d{1,5})\s*)?$/.exec(spec)
  if (!match) return null
  const port = Number(match[1])
  if (port < 1 || port > MAX_PORT) return null
  if (match[2] === undefined) return { port }
  const end = Number(match[2])
  if (end < port || end > MAX_PORT) return null
  return { port, port_end: end }
}

// ref: 0fac7521ca41
