import { lazy, type ComponentType, type LazyExoticComponent } from 'react'
import type { AppDetail } from '../../types/appDetail'
import type { SettingsCardKey } from './groups'

export interface SettingCardProps {
  app: AppDetail
}

type Card = LazyExoticComponent<ComponentType<SettingCardProps>>

// One chunk per card: it loads when its sheet opens, not with the page.
function byName(load: () => Promise<ComponentType<{ appName: string }>>): Card {
  return lazy(async () => {
    const Inner = await load()
    return {
      default: ({ app }: SettingCardProps) => <Inner appName={app.name} />,
    }
  })
}

function byApp(load: () => Promise<ComponentType<{ app: AppDetail }>>): Card {
  return lazy(async () => {
    const Inner = await load()
    return { default: ({ app }: SettingCardProps) => <Inner app={app} /> }
  })
}

export const SETTING_CARDS: Record<SettingsCardKey, Card> = {
  buildHooks: byName(
    async () => (await import('../BuildHooksCard')).BuildHooksCard,
  ),
  buildCache: byName(
    async () => (await import('../BuildCacheCard')).BuildCacheCard,
  ),
  buildRunner: byName(
    async () =>
      (await import('../buildRunners/RunnerPreferenceCard'))
        .RunnerPreferenceCard,
  ),
  port: byApp(async () => (await import('../PortEditor')).PortEditor),
  startCommand: byApp(
    async () => (await import('../StartCommandEditor')).StartCommandEditor,
  ),
  publishedPorts: byApp(
    async () => (await import('../PublishedPortsEditor')).PublishedPortsEditor,
  ),
  dnsNames: byApp(
    async () => (await import('../DnsNamesEditor')).DnsNamesEditor,
  ),
  processUser: byApp(
    async () => (await import('../ProcessUserEditor')).ProcessUserEditor,
  ),
  registryLogin: byApp(
    async () => (await import('../AppRegistryLoginCard')).AppRegistryLoginCard,
  ),
  strategy: byApp(
    async () => (await import('../DeployStrategyEditor')).DeployStrategyEditor,
  ),
  rolloutPolicy: byName(
    async () => (await import('../RolloutPolicyCard')).RolloutPolicyCard,
  ),
  hooks: byApp(async () => (await import('../HooksEditor')).HooksEditor),
  safety: byName(
    async () => (await import('../DeploySafetyCard')).DeploySafetyCard,
  ),
  watch: byName(
    async () => (await import('../PostDeployWatchCard')).PostDeployWatchCard,
  ),
  autoRollback: byName(
    async () => (await import('../AutoRollbackCard')).AutoRollbackCard,
  ),
  predeploySnapshot: byName(
    async () =>
      (await import('../PredeploySnapshotCard')).PredeploySnapshotCard,
  ),
  sloBurn: byName(
    async () =>
      (await import('../AutoRollbackSLOBurnCard')).AutoRollbackSLOBurnCard,
  ),
  canary: byName(async () => (await import('../CanaryCard')).CanaryCard),
  freeze: byName(
    async () => (await import('../DeployFreezeCard')).DeployFreezeCard,
  ),
  supplyChain: byName(
    async () =>
      (await import('../SupplyChainSettingsCard')).SupplyChainSettingsCard,
  ),
  secretScan: byName(
    async () =>
      (await import('../SecretScanSettingsCard')).SecretScanSettingsCard,
  ),
  imageRetention: byName(
    async () => (await import('../ImageRetentionCard')).ImageRetentionCard,
  ),
  appExpiry: byName(
    async () => (await import('../AppExpiryCard')).AppExpiryCard,
  ),
  webhookInbox: byName(
    async () => (await import('../WebhookInboxCard')).WebhookInboxCard,
  ),
  devices: byName(
    async () => (await import('../AppDevicesCard')).AppDevicesCard,
  ),
  startAfter: byName(
    async () => (await import('../AppStartAfterCard')).AppStartAfterCard,
  ),
  identity: byName(
    async () =>
      (await import('../AppWorkloadIdentityCard')).AppWorkloadIdentityCard,
  ),
  restartSchedule: byName(
    async () =>
      (await import('../AppRestartScheduleCard')).AppRestartScheduleCard,
  ),
  scheduled: byName(
    async () => (await import('../ScheduledDeployCard')).ScheduledDeployCard,
  ),
  cancelSuperseded: byName(
    async () => (await import('../CancelSupersededCard')).CancelSupersededCard,
  ),
  preview: byName(
    async () => (await import('../PreviewSettingsCard')).PreviewSettingsCard,
  ),
  imageAutoUpdate: byName(
    async () => (await import('../ImageAutoUpdateCard')).ImageAutoUpdateCard,
  ),
  badge: byName(
    async () => (await import('../BadgeSettingsCard')).BadgeSettingsCard,
  ),
  githubActions: byName(
    async () => (await import('../GitHubActionsCard')).GitHubActionsCard,
  ),
  ciDeploy: byName(async () => (await import('../CIDeployCard')).CIDeployCard),
  ciTemplates: byName(
    async () => (await import('../CITemplatesCard')).CITemplatesCard,
  ),
}

/** Cards with pipeline files need a wider sheet. */
export const WIDE_SETTINGS: ReadonlySet<SettingsCardKey> = new Set([
  'githubActions',
  'ciDeploy',
  'ciTemplates',
])

// ref: 7e4b4b2d41a6
