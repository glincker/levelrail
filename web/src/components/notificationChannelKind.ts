// Shared kind display metadata for notification channels, mirroring
// backupTargetProvider.ts's own PROVIDER_LABEL shape exactly, used by
// both the connect dialog's picker and the settings table.

import type {
  BuiltinNotificationChannelKind,
  NotificationChannelKind,
} from '../types/notificationChannel'
import type { BrandIconName } from './BrandIcon'
import { INTEGRATION_GLYPHS } from '../lib/integrationBrands'
import i18n from '../i18n'

void i18n.loadNamespaces('integrations')

// Getters so the few kinds that are ordinary words follow the active language.
function word(kind: string, fallback: string): string {
  return i18n.t(`integrations:channelKind.${kind}`, { defaultValue: fallback })
}

export const CHANNEL_KIND_LABEL: Record<
  BuiltinNotificationChannelKind,
  string
> = {
  slack: 'Slack',
  discord: 'Discord',
  telegram: 'Telegram',
  get generic() {
    return word('generic', 'Generic webhook')
  },
  get email() {
    return word('email', 'Email')
  },
  pushover: 'Pushover',
  pagerduty: 'PagerDuty',
  teams: 'Microsoft Teams',
  resend: 'Resend',
  ntfy: 'ntfy',
  gotify: 'Gotify',
  mattermost: 'Mattermost',
  lark: 'Lark',
  rocketchat: 'Rocket.Chat',
  opsgenie: 'Opsgenie',
  webex: 'Webex',
  googlechat: 'Google Chat',
  matrix: 'Matrix',
  zulip: 'Zulip',
  get webpush() {
    return word('webpush', 'Browser push')
  },
}

const PLUGIN_PREFIX = 'plugin:'

export function isPluginKind(kind: string): kind is `plugin:${string}` {
  return kind.startsWith(PLUGIN_PREFIX) && kind.length > PLUGIN_PREFIX.length
}

export function pluginKindName(kind: string): string {
  return kind.slice(PLUGIN_PREFIX.length)
}

export function channelKindLabel(kind: NotificationChannelKind): string {
  return isPluginKind(kind) ? pluginKindName(kind) : CHANNEL_KIND_LABEL[kind]
}

export function channelKindBrand(kind: NotificationChannelKind): string {
  if (isPluginKind(kind)) return pluginKindName(kind)
  return CHANNEL_KIND_BRAND_ICON[kind] ?? ''
}

// Kinds with a brand mark, derived from the shared integration mapping; the
// rest (generic, email, webpush) render through a UI icon chosen by the caller.
export const CHANNEL_KIND_BRAND_ICON: Partial<
  Record<BuiltinNotificationChannelKind, BrandIconName>
> = Object.fromEntries(
  Object.entries(INTEGRATION_GLYPHS.notify).flatMap(([kind, spec]) =>
    spec.brand ? [[kind, spec.brand]] : [],
  ),
)
