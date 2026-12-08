// CLI behind each status page setting, as checked against
// cmd/levelrail-cli/status_page*.go. Never invent one.
import { shellQuote } from './cliCommands'
import type { ResolvedCommands } from './settingCommands'
import type { StatusSettingId } from './statusPageSettingsIndex'

export interface StatusCommandValues {
  enabled: boolean
  title: string
  accent?: string
  host: string
}

const q = (v: string | undefined, placeholder: string) =>
  v ? shellQuote(v) : placeholder

export function statusPageCommands(
  id: StatusSettingId,
  client: string,
  v: StatusCommandValues,
): ResolvedCommands {
  const table: Record<StatusSettingId, [view: string[], change: string[]]> = {
    'sp.publish': [
      ['get'],
      [
        `set ${v.enabled ? '--disable' : '--enable'} --title ${q(v.title, 'TITLE')}`,
      ],
    ],
    'sp.branding': [['get'], [`set --accent ${q(v.accent, "'#RRGGBB'")}`]],
    'sp.domain': [
      ['domain check --refresh'],
      [
        `set --domain ${q(v.host, 'HOST')}`,
        'domain dns',
        'domain dns --confirm',
        'domain renew',
      ],
    ],
    'sp.components': [
      ['components list', 'group list'],
      ['components add --kind app --target APP --name NAME'],
    ],
    'sp.incidents': [
      ['incidents list'],
      ['incidents create --title TITLE --impact minor --body TEXT'],
    ],
    'sp.subscribers': [['subscribers list', 'subscribers export'], []],
    'sp.webhooks': [['webhooks list'], ['webhooks add --url HTTPS_URL']],
    'sp.links': [['badge COMPONENT --format md'], []],
    'sp.uptime': [['uptime-report --month YYYY-MM'], []],
  }
  const [view, change] = table[id]
  const full = (line: string) => `${client} status-page ${line}`
  return { view: view.map(full), change: change.map(full) }
}

// ref: 1988554d095c
