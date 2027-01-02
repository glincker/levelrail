// Single source for the settings stages so the pipeline and the grouped rows
// cannot drift apart.
export const SETTINGS_GROUP_IDS = [
  'build',
  'run',
  'safety',
  'automation',
] as const

export type SettingsGroupId = (typeof SETTINGS_GROUP_IDS)[number]

// Keys of deploySettings.cards in common.json; typed so t() stays checked.
export type SettingsCardKey =
  | 'buildHooks'
  | 'buildCache'
  | 'buildRunner'
  | 'supplyChain'
  | 'secretScan'
  | 'port'
  | 'registryLogin'
  | 'strategy'
  | 'rolloutPolicy'
  | 'hooks'
  | 'safety'
  | 'watch'
  | 'autoRollback'
  | 'predeploySnapshot'
  | 'sloBurn'
  | 'canary'
  | 'freeze'
  | 'scheduled'
  | 'cancelSuperseded'
  | 'preview'
  | 'imageAutoUpdate'
  | 'badge'
  | 'githubActions'
  | 'ciDeploy'
  | 'imageRetention'
  | 'appExpiry'
  | 'restartSchedule'
  | 'startAfter'
  | 'identity'
  | 'devices'
  | 'webhookInbox'
  | 'ciTemplates'
  | 'processUser'
  | 'dnsNames'
  | 'publishedPorts'
  | 'startCommand'
