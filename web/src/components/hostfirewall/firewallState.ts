import type { ExposureFinding, ExposureReport } from '../../types/exposure'
import type {
  HostFirewall,
  HostFirewallPublishedPort,
} from '../../types/hostFirewall'
import { isShellCommand } from '../../lib/shellCommand'

export type FirewallState = 'protected' | 'off' | 'unmanaged' | 'unknown'

// Only ufw is managed; an older server sends neither field.
export function hostFacts(data: HostFirewall) {
  const managed = data.managed ?? data.installed
  const backend = data.backend ?? (data.installed ? 'ufw' : 'none')
  return { managed, backend }
}

export function firewallState(data: HostFirewall | undefined): FirewallState {
  if (!data) return 'unknown'
  const { managed, backend } = hostFacts(data)
  if (managed) return data.active ? 'protected' : 'off'
  return backend === 'none' ? 'unknown' : 'unmanaged'
}

const LOOPBACK_BINDS = new Set(['127.0.0.1', '::1', 'localhost'])

export function portState(p: HostFirewallPublishedPort, managed: boolean) {
  if (p.filtered === false)
    return { variant: 'warning', label: 'hostFirewall.notFiltered' } as const
  if (!managed)
    return { variant: 'muted', label: 'hostFirewall.notChecked' } as const
  if (p.allowed)
    return { variant: 'success', label: 'hostFirewall.allowed' } as const
  return LOOPBACK_BINDS.has(p.bind_address)
    ? ({ variant: 'muted', label: 'hostFirewall.localOnly' } as const)
    : ({ variant: 'warning', label: 'hostFirewall.notAllowed' } as const)
}

export interface PublishedRow {
  key: string
  finding?: ExposureFinding
  local: boolean
  host?: HostFirewallPublishedPort
}

// One row per published port: the audit finding, plus what the host firewall says about it.
export function publishedRows(
  report: ExposureReport | undefined,
  host: HostFirewall | undefined,
): PublishedRow[] {
  const hostPorts = host?.published_ports ?? []
  const matched = new Set<HostFirewallPublishedPort>()
  const rows: PublishedRow[] = (report?.nodes ?? []).flatMap((node) =>
    (node.findings ?? []).map((finding) => {
      const own = node.local
        ? hostPorts.find(
            (p) =>
              p.port === finding.host_port && p.protocol === finding.protocol,
          )
        : undefined
      if (own) matched.add(own)
      return {
        key: `${node.node_id}:${finding.protocol}:${finding.host_port}:${finding.container}`,
        finding,
        local: node.local,
        host: own,
      }
    }),
  )
  for (const p of hostPorts) {
    if (matched.has(p)) continue
    rows.push({
      key: `host:${p.protocol}:${p.port}:${p.app}:${p.service ?? ''}`,
      local: true,
      host: p,
    })
  }
  return rows
}

const TOOL_BY_BINARY: [RegExp, string][] = [
  [/^(sudo )?ufw /, 'ufw'],
  [/^(sudo )?firewall-cmd /, 'firewalld'],
  [/^(sudo )?nft /, 'nftables'],
  [/^(sudo )?iptables /, 'iptables'],
]

function toolOf(command: string, fallback: string): string {
  return TOOL_BY_BINARY.find(([re]) => re.test(command))?.[1] ?? fallback
}

// The doctor fix is one command, "(tool) command; ..." for every tool, or prose.
function parseFix(fix: string, backend: string) {
  if (fix.startsWith('(')) {
    return fix.split('; ').flatMap((part) => {
      const m = /^\((\w+)\) (.+)$/.exec(part)
      return m ? [{ tool: m[1] ?? backend, command: m[2] ?? '' }] : []
    })
  }
  return isShellCommand(fix)
    ? [{ tool: toolOf(fix, backend), command: fix }]
    : []
}

/** Commands grouped per tool. The first source naming a tool wins, so one tool is never worded twice. */
export function cliSteps(
  host: HostFirewall | undefined,
  fix: string | undefined,
): { label: string; command: string }[] {
  const facts = host ? hostFacts(host) : { managed: false, backend: 'none' }
  const fromHost = (host?.commands ?? []).map((command) => ({
    tool: toolOf(command, facts.backend),
    command,
  }))
  const fromFix = fix ? parseFix(fix, facts.backend) : []
  // A managed firewall's doctor fix is the specific repair; the host list is the whole enable sequence.
  const sources = facts.managed ? [fromFix, fromHost] : [fromHost, fromFix]
  const groups = new Map<string, string[]>()
  for (const source of sources) {
    const taken = new Set(groups.keys())
    for (const { tool, command } of source) {
      if (taken.has(tool)) continue
      groups.set(tool, [...(groups.get(tool) ?? []), command])
    }
  }
  return [...groups].map(([label, commands]) => ({
    label,
    command: commands.join('\n'),
  }))
}
