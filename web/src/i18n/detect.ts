import { SUPPORTED_LANGUAGES } from './supported'
import { PSEUDO_LOCALE } from './pseudo'

// Browser tags that name a supported language under another code. Commonwealth English maps to en-GB. Regional Portuguese
// maps to the Brazilian files and any Simplified Chinese tag to zh-CN.
const ALIASES: Record<string, string> = {
  'en-au': 'en-GB',
  'en-nz': 'en-GB',
  'en-ie': 'en-GB',
  'en-za': 'en-GB',
  'en-in': 'en-GB',
  pt: 'pt-BR',
  'pt-pt': 'pt-BR',
  zh: 'zh-CN',
  'zh-hans': 'zh-CN',
  'zh-sg': 'zh-CN',
  nb: 'no',
  nn: 'no',
}

// Maps a detected browser or stored language tag onto a supported code, or returns it unchanged.
export function normalizeDetectedLanguage(raw: string): string {
  const tag = raw.replace('_', '-')
  const lower = tag.toLowerCase()
  if (import.meta.env.DEV && lower === PSEUDO_LOCALE.toLowerCase())
    return PSEUDO_LOCALE
  const exact = SUPPORTED_LANGUAGES.find((c) => c.toLowerCase() === lower)
  if (exact) return exact
  const alias = ALIASES[lower]
  if (alias) return alias
  const parts = lower.split('-')
  // Traditional Chinese is not covered by zh-CN, so it falls through to English.
  if (
    parts[0] === 'zh' &&
    parts.some((p) => ['hant', 'tw', 'hk', 'mo'].includes(p))
  )
    return SUPPORTED_LANGUAGES.includes('zh-TW') ? 'zh-TW' : tag
  // Regional tags (es-MX, zh-Hans-CN) resolve to the longest supported or aliased prefix.
  for (let n = parts.length - 1; n >= 1; n--) {
    const head = parts.slice(0, n).join('-')
    const hit =
      ALIASES[head] ?? SUPPORTED_LANGUAGES.find((c) => c.toLowerCase() === head)
    if (hit) return hit
  }
  return tag
}
