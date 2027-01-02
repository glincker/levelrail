// Guided fix for a compose file naming a network it does not declare
// (internal/compose/networks.go refuses it, or ignores it with a notice).

const UNDECLARED = [
  /networks\.(.+?): the network is not declared under the top level networks/,
  /network "([^"]+)" is not declared under the top level networks/,
]

const TOP_LEVEL_NETWORKS = /^(["']?)networks\1\s*:/
const EMPTY_BLOCK = /^(["']?)networks\1\s*:\s*(\{\s*\})?\s*(#.*)?$/

export function undeclaredNetworks(messages: string[]): string[] {
  const names = messages.flatMap((message) =>
    UNDECLARED.map((re) => re.exec(message)?.[1]).filter(
      (n) => n !== undefined,
    ),
  )
  return [...new Set(names)]
}

// Returns null when the top level networks key is written in a shape that
// cannot be extended safely, such as a filled flow mapping.
export function declareNetwork(yaml: string, name: string): string | null {
  const key = /^[\w.-]+$/.test(name) ? name : JSON.stringify(name)
  const lines = yaml.split('\n')
  const at = lines.findIndex((line) => TOP_LEVEL_NETWORKS.test(line))
  if (at === -1) {
    const body = yaml.endsWith('\n') || !yaml ? yaml : `${yaml}\n`
    return `${body}networks:\n  ${key}: {}\n`
  }
  if (!EMPTY_BLOCK.test(lines[at] ?? '')) return null
  const child = lines
    .slice(at + 1)
    .find((line) => line.trim() && !line.trim().startsWith('#'))
  const indent = /^[ \t]+/.exec(child ?? '')?.[0] ?? '  '
  lines.splice(at, 1, 'networks:', `${indent}${key}: {}`)
  return lines.join('\n')
}
