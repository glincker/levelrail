import type { HeaderRule } from '../../queries/domainPolicyTypes'

// The server only gives the recommended value inside the CLI command, quoted
// at the end as --value "...".
export function headerRuleFromCommand(
  name: string,
  command: string | undefined,
): HeaderRule | null {
  const quoted = command?.match(/ --value ("(?:[^"\\]|\\.)*")$/)?.[1]
  if (!quoted) return null
  try {
    const value: unknown = JSON.parse(quoted)
    return typeof value === 'string'
      ? { side: 'response', op: 'set', name, value }
      : null
  } catch {
    return null
  }
}

// ref: 1c85370396e7
