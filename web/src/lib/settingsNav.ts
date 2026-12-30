import type { ComponentType } from 'react'
import {
  ActivityGlassIcon,
  ArrowUpGlassIcon,
  BellGlassIcon,
  BotGlassIcon,
  BroomGlassIcon,
  ChartColumnGlassIcon,
  ChartLineGlassIcon,
  ClipboardListGlassIcon,
  ClockGlassIcon,
  CloudCheckGlassIcon,
  NetworkGlassIcon,
  CodeGlassIcon,
  CoffeeGlassIcon,
  DatabaseGlassIcon,
  DownloadGlassIcon,
  FileCodeGlassIcon,
  FileSearchGlassIcon,
  FlaskConicalGlassIcon,
  GaugeGlassIcon,
  GitBranchGlassIcon,
  GitForkGlassIcon,
  GlobeGlassIcon,
  IdCardGlassIcon,
  IdCardLanyardGlassIcon,
  KeyGlassIcon,
  LayersGlassIcon,
  LayoutGridGlassIcon,
  LockGlassIcon,
  MailGlassIcon,
  PackageGlassIcon,
  PlugGlassIcon,
  RestoreGlassIcon,
  SettingsGlassIcon,
  Share2GlassIcon,
  ShareGlassIcon,
  ShieldCheckGlassIcon,
  ShieldGlassIcon,
  SlidersHorizontalGlassIcon,
  SmartphoneGlassIcon,
  SocialGithubGlassIcon,
  SocialGitlabGlassIcon,
  TerminalGlassIcon,
  UniversityGlassIcon,
  UploadGlassIcon,
  PaletteGlassIcon,
  UserGlassIcon,
  UsersGlassIcon,
  WebhookGlassIcon,
  WrenchGlassIcon,
} from '@thesvg/ui-react'
import type { ExperimentalFeature } from './experimental'
import { registryPath } from './navRegistry'

import type settingsEn from '../locales/en/settings.json'
import type paletteSettingsEn from '../locales/en/paletteSettings.json'

// Pages whose labels live in the paletteSettings namespace instead of settings.
export type PaletteSettingsItemId = keyof (typeof paletteSettingsEn)['items']
export type SettingsItemId =
  keyof (typeof settingsEn)['nav']['items'] | PaletteSettingsItemId
export type SettingsAreaId = keyof (typeof settingsEn)['nav']['areas']

export interface SettingsNavItem {
  id: SettingsItemId
  to: string
  icon: ComponentType<{ className?: string }>
  feature?: ExperimentalFeature
  /** Listed on this page, so menus show the page instead; search still finds it. */
  under?: SettingsItemId
}

export interface SettingsNavSection {
  id: SettingsAreaId
  items: SettingsNavItem[]
}

// Single source of truth for every settings page. Labels live in
// locales/en/settings.json under nav.areas.<id> and nav.items.<id>, read
// through useSettingsNav, so the hub and the sidebar never drift apart.
export const settingsNavSections: SettingsNavSection[] = [
  {
    id: 'general',
    items: [
      {
        id: 'account',
        to: registryPath('settings-account'),
        icon: UserGlassIcon,
      },
      {
        id: 'general',
        to: registryPath('settings-general'),
        icon: SettingsGlassIcon,
      },
      {
        id: 'appearance',
        to: registryPath('settings-appearance'),
        icon: PaletteGlassIcon,
      },
      {
        id: 'organizations',
        to: registryPath('settings-organizations'),
        icon: UniversityGlassIcon,
      },
      {
        id: 'import-platform',
        to: registryPath('migrate'),
        icon: DownloadGlassIcon,
      },
    ],
  },
  {
    id: 'deploys',
    items: [
      {
        id: 'deploy-policies',
        to: registryPath('settings-deploy-policies'),
        icon: ShieldCheckGlassIcon,
      },
      {
        id: 'deploy-freezes',
        to: registryPath('settings-deploy-freezes'),
        icon: ShieldCheckGlassIcon,
      },
      {
        id: 'build-performance',
        to: registryPath('settings-build-performance'),
        icon: ClockGlassIcon,
      },
      {
        id: 'environments',
        to: registryPath('settings-environments'),
        icon: LayersGlassIcon,
        feature: 'global-environments',
      },
      {
        id: 'stacks',
        to: registryPath('settings-stacks'),
        icon: LayersGlassIcon,
        feature: 'iac',
      },
      {
        id: 'stack-templates',
        to: registryPath('settings-stack-templates'),
        icon: LayoutGridGlassIcon,
        feature: 'iac',
      },
      {
        id: 'infrastructure',
        to: registryPath('settings-infrastructure'),
        icon: FileCodeGlassIcon,
        feature: 'iac',
      },
    ],
  },
  {
    id: 'access',
    items: [
      {
        id: 'users',
        to: registryPath('settings-users'),
        icon: UsersGlassIcon,
      },
      {
        id: 'teams',
        to: registryPath('settings-teams'),
        icon: UsersGlassIcon,
      },
      {
        id: 'tokens',
        to: registryPath('settings-tokens'),
        icon: KeyGlassIcon,
      },
      {
        id: 'roles',
        to: registryPath('settings-roles'),
        icon: IdCardLanyardGlassIcon,
        feature: 'access-roles',
      },
      {
        id: 'iam-policies',
        to: registryPath('iam-policies'),
        icon: ShieldCheckGlassIcon,
      },
      {
        id: 'sso',
        to: registryPath('settings-sso'),
        icon: IdCardGlassIcon,
        feature: 'saml-scim',
      },
      {
        id: 'oauth',
        to: registryPath('settings-oauth'),
        icon: LockGlassIcon,
      },
      {
        id: 'session-policy',
        to: registryPath('settings-session-policy'),
        icon: ClockGlassIcon,
      },
      {
        id: 'mobile-devices',
        to: registryPath('settings-mobile-devices'),
        icon: SmartphoneGlassIcon,
        feature: 'mobile-api',
      },
      {
        id: 'audit-log',
        to: registryPath('settings-audit-log'),
        icon: RestoreGlassIcon,
      },
      {
        id: 'time-machine',
        to: registryPath('time-machine'),
        icon: RestoreGlassIcon,
      },
    ],
  },
  {
    id: 'security',
    items: [
      {
        id: 'security',
        to: registryPath('settings-security'),
        icon: ShieldGlassIcon,
      },
      {
        id: 'vault',
        to: registryPath('settings-vault'),
        icon: LockGlassIcon,
      },
      {
        id: 'firewall',
        to: registryPath('settings-firewall'),
        icon: ShieldGlassIcon,
      },
      {
        id: 'security-center',
        to: registryPath('security'),
        icon: ShieldCheckGlassIcon,
      },
      {
        id: 'security-runtime',
        to: registryPath('settings-security-runtime'),
        icon: SlidersHorizontalGlassIcon,
      },
      {
        id: 'ssh-keys',
        to: registryPath('settings-ssh-keys'),
        icon: KeyGlassIcon,
      },
    ],
  },
  {
    id: 'developer',
    items: [
      {
        id: 'cli-access',
        to: registryPath('settings-cli-access'),
        icon: TerminalGlassIcon,
      },
      {
        id: 'api-explorer',
        to: registryPath('settings-api-explorer'),
        icon: CodeGlassIcon,
      },
      {
        id: 'event-webhooks',
        to: registryPath('settings-event-webhooks'),
        icon: WebhookGlassIcon,
      },
      {
        id: 'plugins',
        to: registryPath('settings-plugins'),
        icon: PlugGlassIcon,
        feature: 'plugins',
      },
      {
        id: 'addons',
        to: registryPath('settings-addons'),
        icon: PackageGlassIcon,
      },
    ],
  },
  {
    id: 'ai',
    items: [
      {
        id: 'agents',
        to: registryPath('settings-agents'),
        icon: PlugGlassIcon,
      },
      {
        id: 'ai-control',
        to: registryPath('settings-ai-control'),
        icon: ShieldCheckGlassIcon,
      },
      {
        id: 'ai-assistant',
        to: registryPath('settings-ai-assistant'),
        icon: BotGlassIcon,
        feature: 'ai-chat',
      },
    ],
  },
  {
    id: 'domains',
    items: [
      {
        id: 'platform',
        to: registryPath('settings-platform'),
        icon: SettingsGlassIcon,
      },
      {
        id: 'domains',
        to: registryPath('domains'),
        icon: GlobeGlassIcon,
      },
      {
        id: 'certificates',
        to: registryPath('settings-certificates'),
        icon: ShieldCheckGlassIcon,
      },
      {
        id: 'cloudflare-tunnel',
        to: registryPath('settings-cloudflare-tunnel'),
        icon: CloudCheckGlassIcon,
      },
      {
        id: 'tailscale',
        to: registryPath('settings-tailscale'),
        icon: NetworkGlassIcon,
      },
    ],
  },
  {
    id: 'backups',
    items: [
      {
        id: 'backup-targets',
        to: registryPath('settings-backup-targets'),
        icon: UploadGlassIcon,
      },
      {
        id: 'control-plane-backup',
        to: registryPath('settings-control-plane-backup'),
        icon: DatabaseGlassIcon,
      },
      {
        id: 'storage',
        to: registryPath('settings-storage'),
        icon: UploadGlassIcon,
      },
      {
        id: 'network-shares',
        to: registryPath('network-shares'),
        icon: DatabaseGlassIcon,
      },
      {
        id: 'dr-report',
        to: registryPath('settings-dr-report'),
        icon: ClipboardListGlassIcon,
      },
    ],
  },
  {
    id: 'notifications',
    items: [
      {
        id: 'notification-channels',
        to: registryPath('settings-notification-channels'),
        icon: WebhookGlassIcon,
      },
      {
        id: 'email',
        to: registryPath('settings-email'),
        icon: MailGlassIcon,
      },
      {
        id: 'status-page',
        to: registryPath('settings-status-page'),
        icon: ActivityGlassIcon,
      },
      {
        id: 'maintenance',
        to: registryPath('settings-maintenance'),
        icon: WrenchGlassIcon,
      },
      {
        id: 'email-templates',
        to: registryPath('settings-email-templates'),
        icon: MailGlassIcon,
        feature: 'mail',
      },
      {
        id: 'email-audiences',
        to: registryPath('settings-email-audiences'),
        icon: UsersGlassIcon,
        feature: 'mail',
      },
      {
        id: 'email-messages',
        to: registryPath('settings-email-messages'),
        icon: MailGlassIcon,
        feature: 'mail',
      },
      {
        id: 'email-log',
        to: registryPath('settings-email-log'),
        icon: FileSearchGlassIcon,
      },
    ],
  },
  {
    id: 'integrations',
    items: [
      {
        id: 'git-connections',
        to: registryPath('settings-git-connections'),
        icon: GitBranchGlassIcon,
      },
      {
        id: 'registry-credentials',
        to: registryPath('registry-credentials'),
        icon: KeyGlassIcon,
      },
      {
        id: 'registry',
        to: registryPath('registry'),
        icon: PackageGlassIcon,
      },
      {
        id: 'github-app',
        under: 'git-connections',
        to: registryPath('settings-github-app'),
        icon: SocialGithubGlassIcon,
      },
      {
        id: 'gitlab-app',
        under: 'git-connections',
        to: registryPath('settings-gitlab-app'),
        icon: SocialGitlabGlassIcon,
      },
      {
        id: 'bitbucket-app',
        under: 'git-connections',
        to: registryPath('settings-bitbucket-app'),
        icon: GitBranchGlassIcon,
      },
      {
        id: 'gitea-app',
        under: 'git-connections',
        to: registryPath('settings-gitea-app'),
        icon: CoffeeGlassIcon,
      },
      {
        id: 'forgejo-app',
        under: 'git-connections',
        to: registryPath('settings-forgejo-app'),
        icon: GitForkGlassIcon,
      },
      {
        id: 'bitbucket-server-app',
        under: 'git-connections',
        to: registryPath('settings-bitbucket-server-app'),
        icon: GitBranchGlassIcon,
      },
      {
        id: 'azure-devops-app',
        under: 'git-connections',
        to: registryPath('settings-azure-devops-app'),
        icon: GitBranchGlassIcon,
      },
    ],
  },
  {
    id: 'updates',
    items: [
      {
        id: 'updates',
        to: registryPath('settings-updates'),
        icon: ArrowUpGlassIcon,
      },
      {
        id: 'database-upgrades',
        to: registryPath('settings-database-upgrades'),
        icon: DatabaseGlassIcon,
      },
      {
        id: 'beta-features',
        to: registryPath('settings-beta-features'),
        icon: FlaskConicalGlassIcon,
      },
      {
        id: 'announcements',
        to: registryPath('settings-announcements'),
        icon: BellGlassIcon,
      },
    ],
  },
  {
    id: 'advanced',
    items: [
      {
        id: 'system-status',
        to: registryPath('settings-system-status'),
        icon: ActivityGlassIcon,
      },
      {
        id: 'containers',
        to: registryPath('settings-containers'),
        icon: LayersGlassIcon,
      },
      {
        id: 'cleanup',
        to: registryPath('settings-cleanup'),
        icon: BroomGlassIcon,
      },
      {
        id: 'control-plane-health',
        to: registryPath('settings-control-plane-health'),
        icon: GaugeGlassIcon,
      },
      {
        id: 'node-providers',
        to: registryPath('node-providers'),
        icon: CloudCheckGlassIcon,
      },
      {
        id: 'observability',
        to: registryPath('settings-observability'),
        icon: ChartLineGlassIcon,
      },
      {
        id: 'data-export',
        to: registryPath('settings-data-export'),
        icon: ShareGlassIcon,
      },
      {
        id: 'traffic-export',
        to: registryPath('settings-traffic-export'),
        icon: Share2GlassIcon,
      },
      {
        id: 'benchmarks',
        to: registryPath('settings-benchmarks'),
        icon: ChartColumnGlassIcon,
      },
    ],
  },
]

// Gated pages stay listed; useSettingsNav marks the switched-off ones locked.
export function visibleSettingsSections(): SettingsNavSection[] {
  return settingsNavSections
}
