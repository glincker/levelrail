import type { ExperimentalFeature } from '@/lib/experimental'
import { registryPath } from '@/lib/navRegistry'
import type { GlobalTo } from './navModel'

// Paths come from the registry; folded pages without an entry stay literal.
const at = (id: string) => registryPath(id) as GlobalTo

// Literal ids keep the shell.navTabs i18n keys type-checked.
export type NavTabId =
  | 'advisor'
  | 'alerts'
  | 'approvals'
  | 'apps'
  | 'assets'
  | 'nas'
  | 'auditLog'
  | 'timeMachine'
  | 'backups'
  | 'bootstrapScripts'
  | 'buildServer'
  | 'cdn'
  | 'certificates'
  | 'channels'
  | 'clusters'
  | 'costs'
  | 'credentials'
  | 'databases'
  | 'dns'
  | 'domains'
  | 'firewall'
  | 'gitWriteback'
  | 'homelab'
  | 'serverLinks'
  | 'iam'
  | 'images'
  | 'imageScanning'
  | 'incidents'
  | 'recover'
  | 'reliability'
  | 'keys'
  | 'loadBalancers'
  | 'mail'
  | 'networkShares'
  | 'nodes'
  | 'pipelines'
  | 'privateNetworks'
  | 'projects'
  | 'providers'
  | 'proxy'
  | 'proxyRepos'
  | 'registry'
  | 'resources'
  | 'security'
  | 'sources'
  | 'status'
  | 'storage'
  | 'tags'
  | 'team'
  | 'templates'
  | 'topology'
  | 'updates'
  | 'usage'
  | 'variables'

export type NavTabGroupId =
  | 'alerts'
  | 'apps'
  | 'pipelines'
  | 'databases'
  | 'storage'
  | 'domains'
  | 'traffic'
  | 'servers'
  | 'cost'
  | 'registry'
  | 'security'

export interface NavTab {
  id: NavTabId
  to: GlobalTo
  feature?: ExperimentalFeature
  // Hidden until the router has the route (DNS lands in another change).
  requiresRoute?: boolean
}

export interface NavTabGroup {
  id: NavTabGroupId
  tabs: readonly NavTab[]
  // Paths whose page already mounts this strip in its own header.
  inPagePaths?: readonly string[]
}

// One strip per folded sidebar row, so every folded page can reach its siblings.
export const NAV_TAB_GROUPS: readonly NavTabGroup[] = [
  {
    id: 'apps',
    tabs: [
      { id: 'apps', to: at('apps') },
      { id: 'variables', to: '/variables' },
      { id: 'sources', to: '/sources' },
      { id: 'gitWriteback', to: '/git-writeback' },
      { id: 'tags', to: '/tags' },
    ],
  },
  {
    id: 'pipelines',
    tabs: [
      { id: 'pipelines', to: at('pipelines') },
      { id: 'buildServer', to: at('build-server') },
      { id: 'approvals', to: at('approvals') },
    ],
  },
  {
    id: 'storage',
    tabs: [
      { id: 'storage', to: at('storage') },
      { id: 'assets', to: at('assets') },
      { id: 'networkShares', to: at('network-shares') },
      { id: 'nas', to: at('nas') },
    ],
  },
  {
    id: 'domains',
    tabs: [
      { id: 'domains', to: at('domains') },
      { id: 'dns', to: at('dns'), requiresRoute: true },
      { id: 'certificates', to: at('settings-certificates') },
    ],
  },
  {
    id: 'traffic',
    tabs: [
      { id: 'proxy', to: at('proxy') },
      { id: 'proxyRepos', to: at('proxy-repos') },
      { id: 'privateNetworks', to: at('private-networks') },
      {
        id: 'loadBalancers',
        to: at('loadbalancers'),
        feature: 'load-balancer',
      },
      { id: 'cdn', to: at('cdn') },
      { id: 'topology', to: at('network') },
    ],
  },
  {
    id: 'alerts',
    tabs: [
      { id: 'alerts', to: at('alerts') },
      { id: 'incidents', to: at('incidents') },
      { id: 'recover', to: at('recover') },
      { id: 'reliability', to: '/reliability' },
      { id: 'status', to: at('status') },
      { id: 'channels', to: at('settings-notification-channels') },
    ],
  },
  {
    id: 'servers',
    tabs: [
      { id: 'nodes', to: at('nodes') },
      { id: 'homelab', to: at('homelab') },
      { id: 'serverLinks', to: at('server-links') },
      { id: 'clusters', to: at('clusters') },
      { id: 'providers', to: at('node-providers') },
      { id: 'bootstrapScripts', to: '/nodes/bootstrap-scripts' },
      { id: 'updates', to: at('update-center') },
    ],
  },
  {
    id: 'registry',
    tabs: [
      { id: 'images', to: '/images' },
      { id: 'registry', to: at('registry') },
      { id: 'credentials', to: at('registry-credentials') },
    ],
  },
  {
    id: 'cost',
    inPagePaths: ['/usage', '/costs'],
    tabs: [
      { id: 'usage', to: at('usage') },
      { id: 'costs', to: '/costs' },
      {
        id: 'advisor',
        to: at('resource-advisor'),
        feature: 'resource-advisor',
      },
      { id: 'resources', to: at('resources') },
    ],
  },
  {
    id: 'security',
    tabs: [
      { id: 'security', to: at('security') },
      { id: 'keys', to: at('settings-tokens') },
      { id: 'team', to: at('settings-users') },
      { id: 'auditLog', to: at('settings-audit-log') },
      { id: 'timeMachine', to: at('time-machine') },
      { id: 'imageScanning', to: '/security/image-scanning' },
      { id: 'iam', to: at('iam-policies') },
    ],
  },
]

// The strip group whose tab is exactly this page; sub-pages keep their own chrome.
export function navTabGroupFor(pathname: string): NavTabGroup | undefined {
  const bare = pathname.length > 1 ? pathname.replace(/\/$/, '') : pathname
  return NAV_TAB_GROUPS.find((g) => g.tabs.some((t) => t.to === bare))
}
