// Data only: what each mode puts first and what it tucks under More.
import type { UsageMode } from './modes'

export interface ModeRanking {
  navGroups?: readonly string[]
  navItems?: Readonly<Record<string, readonly string[]>>
  navMore?: readonly string[]
  cards?: readonly string[]
  cardsMore?: readonly string[]
  settingsAreas?: readonly string[]
  templateCategories?: readonly string[]
  /** Dashboard pack (internal/dashboards/packs) offered as a suggestion. */
  pack?: string
}

export const RANKING: Readonly<Record<UsageMode, ModeRanking>> = {
  hybrid: {},
  server: {
    pack: 'fleet-overview',
    navGroups: ['build', 'data', 'traffic', 'platform'],
    navMore: ['clusters'],
    cards: ['attention', 'apps', 'activity', 'fleet'],
    settingsAreas: ['general', 'domains', 'access', 'security'],
    templateCategories: ['Applications', 'Developer Tools', 'Monitoring'],
  },
  home: {
    pack: 'fleet-overview',
    navGroups: ['build', 'data', 'platform', 'traffic'],
    navItems: { build: ['templates'], data: ['storage', 'backups'] },
    navMore: ['pages', 'pipelines', 'clusters', 'registry', 'usage', 'mail'],
    cards: ['attention', 'apps', 'resources', 'sleep'],
    cardsMore: ['advisor', 'usage'],
    settingsAreas: ['general', 'backups', 'notifications'],
    templateCategories: ['Media', 'Productivity', 'Storage', 'Backups'],
  },
  computer: {
    pack: 'app-health',
    navGroups: ['build', 'data', 'platform', 'traffic'],
    navItems: { build: ['apps', 'templates'], data: ['databases'] },
    navMore: [
      'pages',
      'pipelines',
      'domains',
      'proxy',
      'firewall',
      'mail',
      'nodes',
      'clusters',
      'registry',
      'usage',
    ],
    cards: ['attention', 'apps', 'resources', 'activity'],
    cardsMore: ['fleet', 'sleep', 'advisor', 'usage', 'alerts'],
    settingsAreas: ['general', 'developer', 'ai'],
    templateCategories: ['Developer Tools', 'Database Tools', 'AI'],
  },
}

// ref: 5fa5341f57ce
