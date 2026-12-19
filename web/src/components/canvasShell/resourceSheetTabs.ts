import { NODE_PARAM, parseNode, type ContextNode } from '../../lib/viewContext'

export const SHEET_PARAM = 'sheet'
export { NODE_PARAM }

export const APP_SHEET_TABS = [
  'overview',
  'deployments',
  'variables',
  'domains',
  'metrics',
  'console',
  'settings',
] as const
export const DB_SHEET_TABS = [
  'data',
  'credentials',
  'backups',
  'extensions',
  'metrics',
  'settings',
] as const
export const SERVER_SHEET_TABS = ['overview', 'apps', 'settings'] as const
export type SheetTab =
  | (typeof APP_SHEET_TABS)[number]
  | (typeof DB_SHEET_TABS)[number]
  | (typeof SERVER_SHEET_TABS)[number]

// Tabs without a mounted body open their classic route instead; none are left.
const APP_LINK_PATH: Partial<Record<SheetTab, string>> = {}
const DB_LINK_PATH: Partial<Record<SheetTab, string>> = {}

// Extensions only exist for engines that have them; today that is postgres.
export function sheetTabsFor(node: ContextNode, engine?: string): SheetTab[] {
  if (node.kind === 'app') return [...APP_SHEET_TABS]
  if (node.kind === 'server') return [...SERVER_SHEET_TABS]
  return DB_SHEET_TABS.filter(
    (t) => t !== 'extensions' || engine === 'postgres',
  )
}

export function parseSheetTab(
  node: ContextNode,
  value: unknown,
  engine?: string,
): SheetTab {
  const tabs = sheetTabsFor(node, engine)
  return tabs.find((t) => t === value) ?? tabs[0] ?? 'settings'
}

// Classic route for a tab that is not mounted in the sheet, or undefined when it is.
export function classicPathFor(
  node: ContextNode,
  tab: SheetTab,
): string | undefined {
  // Server settings live on the node page, which is keyed by id, so the sheet resolves it.
  if (node.kind === 'server') return undefined
  const map = node.kind === 'app' ? APP_LINK_PATH : DB_LINK_PATH
  const leaf = map[tab]
  if (!leaf) return undefined
  const root = node.kind === 'app' ? 'apps' : 'databases'
  return `/${root}/${encodeURIComponent(node.name)}/${leaf}`
}

export function nodeFromSearch(value: unknown): ContextNode | undefined {
  const node = parseNode(value)
  // A group frame focuses the camera only, it never opens a sheet.
  return node?.kind === 'group' ? undefined : node
}

// ref: 62569b757224
