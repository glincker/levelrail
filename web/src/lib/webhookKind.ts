import type { BuiltinNotificationChannelKind } from '../types/notificationChannel'

export interface PastedWebhook {
  /** Null when the address names no known service. */
  kind: BuiltinNotificationChannelKind | null
  url: string
}

// Host and path together, so only an unambiguous webhook switches the kind.
const HOOKS: [BuiltinNotificationChannelKind, RegExp, RegExp][] = [
  ['slack', /^hooks\.slack(-gov)?\.com$/, /^\/(services|triggers)\/./],
  ['discord', /^((ptb|canary)\.)?discord(app)?\.com$/, /^\/api\/webhooks\/./],
  ['telegram', /^api\.telegram\.org$/, /^\/bot[^/]+\/./],
  ['ntfy', /^ntfy\.sh$/, /^\/[^/]+/],
  ['teams', /\.webhook\.office\.com$/, /^\/webhook/],
  ['googlechat', /^chat\.googleapis\.com$/, /^\/v1\/spaces\/./],
  ['webex', /^webexapis\.com$/, /^\/v1\/webhooks\/incoming\/./],
  ['lark', /^open\.(larksuite\.com|feishu\.cn)$/, /^\/open-apis\/bot\/./],
]

/** parseWebhook reads an http(s) address, naming the service when it is certain. */
export function parseWebhook(text: string): PastedWebhook | null {
  const raw = text.trim()
  if (raw.length > 2048 || !/^https?:\/\/[^\s]+$/i.test(raw)) return null
  try {
    const url = new URL(raw)
    const host = url.hostname.toLowerCase()
    const hit =
      url.protocol === 'https:'
        ? HOOKS.find(([, h, p]) => h.test(host) && p.test(url.pathname))
        : undefined
    return { kind: hit?.[0] ?? null, url: raw }
  } catch {
    return null
  }
}

// ref: 13853dccd259
