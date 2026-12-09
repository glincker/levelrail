export interface MigrationFinding {
  kind: string
  severity: string
  line?: number
  object?: string
  message: string
  safer: string
}

const PREFIX = 'the migration safety check'
const FINDING = /^\[(\w+)\] (\S+) (.*?): (.*)$/
const SAFER = /^\s*safer: (.*)$/

// A refused deploy carries its findings only as report text in the error message.
export function parseMigrationRefusal(
  message: string,
): { summary: string; findings: MigrationFinding[] } | null {
  if (!message.startsWith(PREFIX)) return null
  const findings: MigrationFinding[] = []
  const rest: string[] = []
  for (const line of message.replace('. [', '.\n[').split('\n')) {
    const head = FINDING.exec(line)
    const safer = SAFER.exec(line)
    const last = findings[findings.length - 1]
    if (head) {
      const [, severity = '', kind = '', object = '', text = ''] = head
      findings.push({ severity, kind, object, message: text, safer: '' })
    } else if (safer && last) {
      last.safer = safer[1] ?? ''
    } else if (line.trim() !== '') {
      rest.push(line.trim())
    }
  }
  return { summary: rest.join(' '), findings }
}

// ref: 8ba33bca4788
