// One typed index of per-app settings. In-page search, the command palette and
// ?panel deep links read it, so they cannot drift apart.
import type {
  SettingsCardKey,
  SettingsGroupId,
} from '../components/deploySettings/groups'

export type SettingId = SettingsCardKey | 'healthProbe' | 'sleep'

// Health probe and sleep live on their own pages and are listed by the palette hook.
export type AppSettingPage = 'deploy-settings'

export const APP_SETTING_PAGE_PATH = {
  'deploy-settings': '/apps/$name/deploy-settings',
} as const satisfies Record<AppSettingPage, string>

export interface AppSettingEntry {
  id: SettingsCardKey
  page: AppSettingPage
  stage: SettingsGroupId
  /** Extra match words, ranked with the translated title and description. */
  keywords: string
  recommended?: boolean
}

function entry(
  stage: SettingsGroupId,
  id: SettingsCardKey,
  keywords: string,
  recommended?: boolean,
): AppSettingEntry {
  return { id, page: 'deploy-settings', stage, keywords, recommended }
}

export const APP_SETTINGS: readonly AppSettingEntry[] = [
  entry('build', 'buildHooks', 'webhook url trigger'),
  entry('build', 'buildCache', 'buildkit layers bucket'),
  entry('build', 'buildRunner', 'builder node placement'),
  entry('run', 'port', 'listen expose http', true),
  entry('run', 'processUser', 'user uid group root working directory workdir'),
  entry('run', 'dnsNames', 'internal dns name hostname alias mesh'),
  entry('run', 'publishedPorts', 'published ports udp tcp bind address expose'),
  entry('run', 'startCommand', 'start command entrypoint argv cmd'),
  entry('run', 'registryLogin', 'private image pull credential docker ghcr'),
  entry('run', 'strategy', 'rolling recreate blue-green replicas'),
  entry('run', 'rolloutPolicy', 'surge unavailable waves'),
  entry('run', 'devices', 'usb serial radio video camera gpu'),
  entry('run', 'hooks', 'predeploy postdeploy migration command'),
  entry('safety', 'safety', 'readiness gate drain stable window', true),
  entry('safety', 'watch', 'post-deploy regression restarts', true),
  entry('safety', 'autoRollback', 'crashloop revert', true),
  entry('safety', 'predeploySnapshot', 'database backup before deploy', true),
  entry('safety', 'sloBurn', 'error budget burn rate'),
  entry('safety', 'canary', 'traffic weight stages progressive'),
  entry('safety', 'freeze', 'window holiday block deploys'),
  entry('safety', 'supplyChain', 'vulnerability scan cve sbom gate'),
  entry('safety', 'secretScan', 'leaked credentials tokens'),
  entry(
    'safety',
    'identity',
    'workload oidc token federation aws gcp azure vault',
  ),
  entry('safety', 'imageRetention', 'keep images cleanup disk'),
  entry('safety', 'appExpiry', 'expire delete temporary ttl'),
  entry('automation', 'startAfter', 'boot order depends on wait database'),
  entry('automation', 'restartSchedule', 'cron restart interval'),
  entry('automation', 'scheduled', 'cron deploy later'),
  entry('automation', 'cancelSuperseded', 'queue newer replace'),
  entry('automation', 'preview', 'thumbnail screenshot history'),
  entry('automation', 'imageAutoUpdate', 'registry tag semver'),
  entry('automation', 'badge', 'readme status shield'),
  entry('automation', 'githubActions', 'workflow checks deployment'),
  entry('automation', 'ciDeploy', 'oidc trust token pipeline'),
  entry(
    'automation',
    'webhookInbox',
    'webhook inbox signed replay delivery github',
  ),
  entry('automation', 'ciTemplates', 'gitlab circleci jenkins buildkite'),
]

export function isAppSettingId(id: string): id is SettingsCardKey {
  return APP_SETTINGS.some((e) => e.id === id)
}

/** Every word of the query must appear somewhere; title matches rank first. */
export function filterSettings<
  T extends { title: string; description: string; keywords: string },
>(items: readonly T[], query: string): T[] {
  const words = query.toLowerCase().split(/\s+/).filter(Boolean)
  if (words.length === 0) return []
  const hits = items.filter((item) => {
    const text =
      `${item.title} ${item.description} ${item.keywords}`.toLowerCase()
    return words.every((w) => text.includes(w))
  })
  const inTitle = (item: T) =>
    words.every((w) => item.title.toLowerCase().includes(w)) ? 0 : 1
  return hits.sort((a, b) => inTitle(a) - inTitle(b))
}

// ref: c5f58133b0fb
