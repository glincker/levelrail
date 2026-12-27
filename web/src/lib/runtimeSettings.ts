import type {
  RuntimeSetting,
  RuntimeSettingCategory,
  RuntimeSettingValue,
  RuntimeSettingWrite,
} from '../types/runtimeSettings'

export const CATEGORY_ORDER: RuntimeSettingCategory[] = [
  'security',
  'networking',
  'deploys',
  'observability',
  'experimental',
  'retention',
]

export function groupByCategory(
  settings: RuntimeSetting[],
): { category: RuntimeSettingCategory; items: RuntimeSetting[] }[] {
  return CATEGORY_ORDER.map((category) => ({
    category,
    items: settings.filter((s) => s.category === category),
  })).filter((g) => g.items.length > 0)
}

export function listFromText(text: string): string[] {
  return text
    .split('\n')
    .map((l) => l.trim())
    .filter((l) => l !== '')
}

export function draftOf(value: RuntimeSettingValue): string {
  if (Array.isArray(value)) return value.join('\n')
  return String(value)
}

/** valueLabelKey names the runtimeSettings key for values that are words, not data. */
export function valueLabelKey(
  value: RuntimeSettingValue,
): 'values.true' | 'values.false' | 'values.empty' | null {
  if (value === true) return 'values.true'
  if (value === false) return 'values.false'
  if (value === '' || (Array.isArray(value) && value.length === 0)) {
    return 'values.empty'
  }
  return null
}

export function toWrite(
  setting: RuntimeSetting,
  draft: string,
): RuntimeSettingWrite {
  return setting.kind === 'string_list' ? listFromText(draft) : draft.trim()
}

/** Only turning a protection on is exempt from the weakening confirmation. */
export function needsConfirm(
  setting: RuntimeSetting,
  next: RuntimeSettingWrite,
): boolean {
  if (setting.risk !== 'weakens_security') return false
  return !(setting.kind === 'bool' && next === true)
}

// Several categories reuse a short id; its locale item belongs to one key only.
export const SHARED_ITEM_OWNERS: Record<string, string> = {
  enabled: 'cleanup.enabled',
  interval: 'cleanup.interval',
  maxBodyBytes: 'api.max_body_bytes',
  maxConcurrent: 'deploy.max_concurrent',
  memoryLimitMb: 'builds.memory_limit_mb',
  statusTimeout: 'games.status_timeout',
  uploadMaxBytes: 'assets.upload_max_bytes',
}

function camelId(path: string): string {
  return path
    .split(/[._-]+/)
    .filter((p) => p !== '')
    .map((p, i) => (i === 0 ? p : p.charAt(0).toUpperCase() + p.slice(1)))
    .join('')
}

export type SettingUnit =
  | 'bytes'
  | 'mb'
  | 'kbPerSec'
  | 'percent'
  | 'seconds'
  | 'minutes'
  | 'hours'
  | 'days'
  | 'perMinute'
  | 'perHour'

// Registry keys end in their unit; the first match wins.
const UNIT_SUFFIXES: [RegExp, SettingUnit][] = [
  [/_kb_per_sec$/, 'kbPerSec'],
  [/(_rpm|_per_minute)$/, 'perMinute'],
  [/_per_hour$/, 'perHour'],
  [/_bytes$/, 'bytes'],
  [/_mb$/, 'mb'],
  [/(_percent|_pct)$/, 'percent'],
  [/_seconds$/, 'seconds'],
  [/_minutes$/, 'minutes'],
  [/_hours$/, 'hours'],
  [/_days$/, 'days'],
]

/** settingUnit reads the unit from an int setting's key, or null when it has none. */
export function settingUnit(setting: RuntimeSetting): SettingUnit | null {
  if (setting.kind !== 'int') return null
  return UNIT_SUFFIXES.find(([re]) => re.test(setting.key))?.[1] ?? null
}

/** settingItemId maps a registry key to its locale item id: the segment after the category prefix, camel-cased. */
export function settingItemId(key: string): string {
  const rest = key.includes('.') ? key.slice(key.indexOf('.') + 1) : key
  const id = camelId(rest)
  const owner = SHARED_ITEM_OWNERS[id]
  // A non-owner gets its full-key id, so it never borrows another setting's text.
  return owner && owner !== key ? camelId(key) : id
}

export interface RuntimeSettingFilter {
  query: string
  changedOnly: boolean
  /** Keeps only settings held below their safe default. */
  weakerOnly?: boolean
  /** Limits the list to one category; omit for all. */
  category?: RuntimeSettingCategory
}

/** Pure filter: matches title, description, key and env name; changedOnly keeps non-default sources. */
export function filterSettings(
  settings: RuntimeSetting[],
  filter: RuntimeSettingFilter,
  text: (s: RuntimeSetting) => { title: string; description: string },
): RuntimeSetting[] {
  const needle = filter.query.trim().toLowerCase()
  return settings.filter((s) => {
    if (filter.changedOnly && s.source === 'default') return false
    if (filter.weakerOnly && !s.weaker_than_default) return false
    if (filter.category && s.category !== filter.category) return false
    if (needle === '') return true
    const { title, description } = text(s)
    return [title, description, s.key, s.env].some((v) =>
      v.toLowerCase().includes(needle),
    )
  })
}

export const categoryAnchor = (category: RuntimeSettingCategory) =>
  `runtime-cat-${category}`

/** parseCategory validates a URL search value; anything unknown means all categories. */
export function parseCategory(
  raw: unknown,
): RuntimeSettingCategory | undefined {
  return CATEGORY_ORDER.find((c) => c === raw)
}

export interface TextPart {
  text: string
  match: boolean
}

/** Splits text around case-insensitive occurrences of the query, for highlighting. */
export function splitMatches(text: string, query: string): TextPart[] {
  const needle = query.trim().toLowerCase()
  if (needle === '') return [{ text, match: false }]
  const lower = text.toLowerCase()
  const parts: TextPart[] = []
  let from = 0
  for (;;) {
    const at = lower.indexOf(needle, from)
    if (at < 0) break
    if (at > from) parts.push({ text: text.slice(from, at), match: false })
    parts.push({ text: text.slice(at, at + needle.length), match: true })
    from = at + needle.length
  }
  if (from < text.length) parts.push({ text: text.slice(from), match: false })
  return parts.length > 0 ? parts : [{ text, match: false }]
}
