// The CLI behind each setting, as checked against cmd/levelrail-cli usage.
// A setting without a CLI command says `missing`; never invent one.
import type { SettingId } from './appSettingsIndex'
import { shellQuote } from './cliCommands'

export type SettingValues = Record<
  string,
  string | number | boolean | undefined
>

export interface SettingCommandSet {
  /** Read commands, without the client name. */
  view: string[]
  /** Change commands, current values filled in where known. */
  change?: (app: string, v: SettingValues) => string[]
  /** Spec-only settings: a complete patch document for server side apply. */
  yaml?: (app: string) => string
}

type Entry = ((app: string) => SettingCommandSet) | { missing: true }

// An unknown value stays an upper case placeholder for the reader to edit.
function val(v: SettingValues, key: string, placeholder: string): string {
  const raw = v[key]
  return raw === undefined || raw === '' ? placeholder : shellQuote(String(raw))
}

function set(
  view: (a: string) => string[],
  change?: (a: string, v: SettingValues) => string[],
  yaml?: (app: string) => string,
): Entry {
  return (app) => ({
    view: view(shellQuote(app)),
    change: change ? (name, v) => change(shellQuote(name), v) : undefined,
    yaml,
  })
}

const toggle = (v: SettingValues) => (v.enabled ? 'disable' : 'enable')

// Only the listed fields are sent, so the rest of the app stays as it is.
const patchDoc = (block: string[]) => (app: string) =>
  [
    'version: 1',
    'kind: App',
    'metadata:',
    `  name: ${JSON.stringify(app)}`,
    'spec:',
    '  service:',
    ...block.map((line) => `    ${line}`),
  ].join('\n') + '\n'

// One manager per setting: a manager that stops sending a field removes it.
const patchApply = (setting: string) => () => [
  `apply --server-side --field-manager settings-${setting} -f app.yaml`,
]

export const SETTING_COMMANDS: Record<SettingId, Entry> = {
  webhookInbox: set(
    (a) => [`apps inbox list ${a}`],
    (a, v) => [`apps inbox create ${a} ${val(v, 'name', 'NAME')}`],
  ),
  startCommand: { missing: true },
  publishedPorts: { missing: true },
  dnsNames: { missing: true },
  processUser: set(
    (a) => [`apps get ${a} --json`],
    (a, v) => [
      `apps update ${a} --user ${val(v, 'user', 'USER')} --working-dir ${val(v, 'workingDir', 'DIR')}`,
    ],
  ),
  buildHooks: set(
    (a) => [`apps build-hooks list ${a}`],
    (a, v) => [`apps build-hooks create ${a} --name ${val(v, 'name', 'NAME')}`],
  ),
  buildCache: set(
    (a) => [`apps build-cache show ${a}`],
    (a, v) => [
      `apps build-cache set ${a} --target ${val(v, 'target', 'ID')} --mode ${val(v, 'mode', 'max')}`,
    ],
  ),
  buildRunner: set(
    (a) => [`builds runner ${a}`],
    (a, v) => [`builds runner ${a} --mode ${val(v, 'mode', 'auto')}`],
  ),
  port: set(
    (a) => [`apps exposure ${a}`],
    (a, v) => [`apps exposure ${a} --port ${val(v, 'port', 'PORT')}`],
  ),
  registryLogin: set(
    (a) => [`apps get ${a} --json`],
    (a, v) => [
      `apps update ${a} --registry-credential ${val(v, 'credential', 'NAME')}`,
    ],
  ),
  strategy: set(
    (a) => [`apps get ${a} --json`],
    (a, v) => [`apps scale ${a} --strategy ${val(v, 'strategy', 'rolling')}`],
  ),
  rolloutPolicy: set(
    (a) => [`rollout waves ${a}`],
    patchApply('rollout'),
    patchDoc(['rollout:', '  max_surge: "1"', '  max_unavailable: "0"']),
  ),
  hooks: set(
    (a) => [`apps get ${a}`, `apps hook-runs ${a}`],
    patchApply('hooks'),
    patchDoc(['hooks:', '  preDeploy: "COMMAND"', '  postDeploy: "COMMAND"']),
  ),
  safety: set(
    (a) => [`apps deploy-safety show ${a}`],
    (a, v) => [
      `apps deploy-safety set ${a} --success-threshold ${val(v, 'successThreshold', 'N')} --stable-window ${val(v, 'stableWindow', 'DURATION')}`,
    ],
  ),
  watch: set(
    (a) => [`apps watch get ${a}`],
    (a, v) => [
      `apps watch set ${a} --mode ${val(v, 'mode', 'auto')} --watch-window ${val(v, 'window', 'DURATION')}`,
    ],
  ),
  autoRollback: set(
    (a) => [`apps auto-rollback status ${a}`],
    (a, v) => [`apps auto-rollback ${toggle(v)} ${a}`],
  ),
  predeploySnapshot: set(
    (a) => [`apps settings predeploy-snapshot ${a}`],
    (a, v) => [
      `apps settings predeploy-snapshot ${a} --mode ${val(v, 'mode', 'on')}`,
    ],
  ),
  sloBurn: set(
    (a) => [`apps auto-rollback-slo-burn status ${a}`],
    (a, v) => [
      `apps auto-rollback-slo-burn set ${a} ${val(v, 'mode', 'dry_run')}`,
    ],
  ),
  canary: set(
    (a) => [`apps canary status ${a}`],
    (a, v) => [
      `apps canary start ${a} --image ${val(v, 'image', 'IMAGE')} --stages 10,25,50,100 --interval 5m`,
      `apps canary promote ${a}`,
      `apps canary abort ${a}`,
    ],
  ),
  freeze: set(
    (a) => [`apps freeze show ${a}`],
    (a, v) => [
      `apps freeze set ${a} --cron ${val(v, 'cron', 'CRON')} --duration ${val(v, 'duration', 'DURATION')}`,
    ],
  ),
  supplyChain: set(
    (a) => [`apps scan status ${a}`],
    (a, v) => [
      `apps scan enable ${a}`,
      `apps scan gate ${a} ${val(v, 'gate', 'warn')}`,
    ],
  ),
  secretScan: set(
    (a) => [`secrets scan ${a} --policy-show`],
    (a, v) => [`secrets scan ${a} --policy ${val(v, 'policy', 'warn')}`],
  ),
  imageRetention: set(
    (a) => [`images retention get ${a}`],
    (a, v) => [`images retention set ${a} --keep ${val(v, 'keep', 'N')}`],
  ),
  appExpiry: set(
    (a) => [`apps expiry ${a}`],
    (a, v) => [`apps expiry ${a} --in ${val(v, 'in', 'DURATION')}`],
  ),
  devices: set(
    (a) => [`apps devices ${a}`],
    (a, v) => [`apps devices ${a} --grant ${val(v, 'path', '/dev/ttyUSB0')}`],
  ),
  identity: set(
    (a) => [`apps identity ${a}`],
    (a, v) => [
      `apps identity ${a} enable --audience ${val(v, 'audience', 'AUDIENCE')}`,
    ],
  ),
  startAfter: set(
    (a) => [`apps start-after ${a}`],
    (a, v) => [`apps start-after ${a} --set ${val(v, 'set', 'database:NAME')}`],
  ),
  restartSchedule: set(
    (a) => [`apps restart-schedule ${a}`],
    (a, v) => [
      `apps restart-schedule ${a} --schedule ${val(v, 'schedule', 'CRON')}`,
    ],
  ),
  scheduled: set(
    (a) => [`apps schedule get ${a}`],
    (a, v) => [
      `apps schedule set ${a} --cron ${val(v, 'cron', 'CRON')} --branch ${val(v, 'branch', 'BRANCH')}`,
    ],
  ),
  cancelSuperseded: set(
    (a) => [`apps cancel-superseded status ${a}`],
    (a, v) => [`apps cancel-superseded ${toggle(v)} ${a}`],
  ),
  preview: set(
    (a) => [`preview status ${a}`],
    (a, v) => [
      `preview enable ${a} --mode ${val(v, 'mode', 'metadata')}`,
      `preview disable ${a}`,
    ],
  ),
  imageAutoUpdate: set(
    (a) => [`apps auto-update status ${a}`],
    (a, v) => [`apps auto-update ${toggle(v)} ${a}`],
  ),
  badge: { missing: true },
  githubActions: set(
    (a) => [`apps github-actions get ${a}`],
    (a, v) => [
      `apps github-actions set ${a} --environment ${val(v, 'environment', 'production')}`,
    ],
  ),
  ciDeploy: set(
    (a) => [`apps ci trust list ${a}`],
    (a, v) => [
      `apps ci trust add ${a} --provider ${val(v, 'provider', 'github')} --repo ${val(v, 'repo', 'REPO')} --ref ${val(v, 'ref', 'REF')}`,
    ],
  ),
  ciTemplates: set(
    (a) => [`apps ci template ${a}`],
    (a, v) => [`apps ci template ${a} ${val(v, 'provider', 'github')}`],
  ),
  healthProbe: set(
    (a) => [`apps health get ${a}`],
    (a, v) => [
      `apps health set ${a} --probe readiness --path ${val(v, 'path', 'PATH')}`,
    ],
  ),
  sleep: set(
    (a) => [`apps sleep status ${a}`],
    (a, v) => [`apps sleep enable ${a} --after ${val(v, 'after', '20m')}`],
  ),
}

export interface ResolvedCommands {
  view: string[]
  change: string[]
  yaml?: string
}

/** Full command lines with the client name, or null when no CLI exists. */
export function settingCommandLines(
  id: SettingId,
  app: string,
  client: string,
  values: SettingValues = {},
): ResolvedCommands | null {
  const found = SETTING_COMMANDS[id]
  if (typeof found !== 'function') return null
  const spec = found(app)
  const full = (line: string) => `${client} ${line}`
  return {
    view: spec.view.map(full),
    change: (spec.change?.(app, values) ?? []).map(full),
    yaml: spec.yaml?.(app),
  }
}

// ref: 6d65181889ab
