import { z } from 'zod'
import i18n from '@/i18n'
import { buildOpsgenieNotifyUrl } from './opsgenieNotifyUrl'
import { buildPushoverNotifyUrl } from './pushoverNotifyUrl'
import { buildResendNotifyUrl } from './resendNotifyUrl'
import { isPluginKind } from '../components/notificationChannelKind'
import type {
  BuiltinNotificationChannelKind,
  NotificationChannelKind,
} from '../types/notificationChannel'

// Lib copy has no useTranslation, so load the namespace here and read it at render or validation time.
void i18n.loadNamespaces('alertLib')

export function alertLibT(
  key: string,
  options: Record<string, unknown> = {},
): string {
  return i18n.t(key, { ns: 'alertLib', ...options })
}

/** The destination to show after a kind change. A plugin's credential never carries over to or from another kind. */
export function destinationForKind(
  next: NotificationChannelKind,
  prev: NotificationChannelKind,
  typed: string,
  saved: { kind: NotificationChannelKind; notify_url: string },
): string {
  if (next === prev || (!isPluginKind(next) && !isPluginKind(prev))) {
    return typed
  }
  return next === saved.kind ? saved.notify_url : ''
}

export const NOTIFICATION_CHANNEL_KIND_ORDER = [
  'slack',
  'discord',
  'telegram',
  'teams',
  'mattermost',
  'lark',
  'rocketchat',
  'webex',
  'googlechat',
  'generic',
  'email',
  'pushover',
  'pagerduty',
  'opsgenie',
  'resend',
  'ntfy',
  'gotify',
  'matrix',
  'zulip',
  'webpush',
] as const

// Destination placeholder and setup-guide link per kind: each URL is the
// platform's own official webhook/bot setup doc.
export const CHANNEL_KIND_META: Record<
  BuiltinNotificationChannelKind,
  { placeholder: string; href?: string }
> = {
  slack: {
    placeholder: 'https://hooks.slack.com/services/...',
    href: 'https://api.slack.com/messaging/webhooks',
  },
  discord: {
    placeholder: 'https://discord.com/api/webhooks/...',
    href: 'https://support.discord.com/hc/en-us/articles/228383668-Intro-to-Webhooks',
  },
  telegram: {
    placeholder: 'https://api.telegram.org/bot<token>/sendMessage?chat_id=...',
    href: 'https://core.telegram.org/bots/tutorial',
  },
  generic: { placeholder: 'https://example.com/webhook' },
  email: { placeholder: 'ops@example.com' },
  pushover: {
    placeholder: '',
    href: 'https://pushover.net/api#registration',
  },
  pagerduty: {
    placeholder: '',
    href: 'https://support.pagerduty.com/docs/services-and-integrations#events-api-v2',
  },
  teams: {
    placeholder: 'https://example.webhook.office.com/webhookb2/...',
    href: 'https://learn.microsoft.com/en-us/microsoftteams/platform/webhooks-and-connectors/how-to/add-incoming-webhook',
  },
  mattermost: {
    placeholder: 'https://mattermost.example.com/hooks/...',
    href: 'https://developers.mattermost.com/integrate/webhooks/incoming/',
  },
  lark: {
    placeholder: 'https://open.larksuite.com/open-apis/bot/v2/hook/...',
    href: 'https://open.larksuite.com/document/client-docs/bot-v3/add-custom-bot',
  },
  resend: { placeholder: '' },
  ntfy: {
    placeholder: 'https://ntfy.sh/my-topic',
    href: 'https://docs.ntfy.sh/publish/',
  },
  gotify: {
    placeholder: 'https://gotify.example.com/message?token=...',
    href: 'https://gotify.net/docs/pushmsg',
  },
  rocketchat: {
    placeholder: 'https://rocketchat.example.com/hooks/...',
    href: 'https://docs.rocket.chat/docs/integrations#incoming-webhook-script',
  },
  opsgenie: { placeholder: '' },
  webex: {
    placeholder: 'https://webexapis.com/v1/webhooks/incoming/...',
    href: 'https://developer.webex.com/messaging/docs/api/guides/webhooks',
  },
  googlechat: {
    placeholder: 'https://chat.googleapis.com/v1/spaces/.../messages?key=...',
    href: 'https://developers.google.com/workspace/chat/quickstart/webhooks',
  },
  matrix: {
    placeholder: 'https://matrix.example.com/?room=!abc:example.com&token=...',
    href: 'https://spec.matrix.org/latest/client-server-api/',
  },
  zulip: {
    placeholder:
      'https://bot%40example.com:API_KEY@zulip.example.com/?stream=ops&topic=alerts',
    href: 'https://zulip.com/api/send-message',
  },
  // No destination URL at all: BrowserPushField renders in its place
  // below, and resolveNotifyUrl always sends "" for this kind.
  webpush: { placeholder: '' },
}

export const channelKindSchema = z.custom<NotificationChannelKind>(
  (v) =>
    typeof v === 'string' &&
    (isPluginKind(v) ||
      (NOTIFICATION_CHANNEL_KIND_ORDER as readonly string[]).includes(v)),
)

export const createChannelSchema = z
  .object({
    name: z
      .string()
      .trim()
      .min(1, { error: () => alertLibT('validation.nameRequired') }),
    kind: channelKindSchema,
    notifyUrl: z.string().trim(),
    pushoverUserKey: z.string().trim(),
    pushoverApiToken: z.string().trim(),
    pagerdutyRoutingKey: z.string().trim(),
    resendApiKey: z.string().trim(),
    resendTo: z.string().trim(),
    resendFrom: z.string().trim(),
    opsgenieApiKey: z.string().trim(),
  })
  .superRefine((data, ctx) => {
    if (data.kind === 'pushover') {
      if (!data.pushoverUserKey) {
        ctx.addIssue({
          code: 'custom',
          message: alertLibT('validation.userKeyRequired'),
          path: ['pushoverUserKey'],
        })
      }
      if (!data.pushoverApiToken) {
        ctx.addIssue({
          code: 'custom',
          message: alertLibT('validation.apiTokenRequired'),
          path: ['pushoverApiToken'],
        })
      }
      return
    }
    if (data.kind === 'pagerduty') {
      if (!data.pagerdutyRoutingKey) {
        ctx.addIssue({
          code: 'custom',
          message: alertLibT('validation.routingKeyRequired'),
          path: ['pagerdutyRoutingKey'],
        })
      }
      return
    }
    if (data.kind === 'resend') {
      if (!data.resendApiKey) {
        ctx.addIssue({
          code: 'custom',
          message: alertLibT('validation.apiKeyRequired'),
          path: ['resendApiKey'],
        })
      }
      if (!data.resendTo) {
        ctx.addIssue({
          code: 'custom',
          message: alertLibT('validation.addressRequired'),
          path: ['resendTo'],
        })
      } else if (!z.email().safeParse(data.resendTo).success) {
        ctx.addIssue({
          code: 'custom',
          message: alertLibT('validation.email'),
          path: ['resendTo'],
        })
      }
      if (data.resendFrom && !z.email().safeParse(data.resendFrom).success) {
        ctx.addIssue({
          code: 'custom',
          message: alertLibT('validation.email'),
          path: ['resendFrom'],
        })
      }
      return
    }
    if (data.kind === 'opsgenie') {
      if (!data.opsgenieApiKey) {
        ctx.addIssue({
          code: 'custom',
          message: alertLibT('validation.apiKeyRequired'),
          path: ['opsgenieApiKey'],
        })
      }
      return
    }
    // webpush has no destination field at all: readiness (has this
    // browser actually subscribed yet) is tracked as component state,
    // not a form field, and enforced in onSubmit below instead.
    if (data.kind === 'webpush') {
      return
    }
    if (!data.notifyUrl) {
      ctx.addIssue({
        code: 'custom',
        message: alertLibT('validation.destinationRequired'),
        path: ['notifyUrl'],
      })
      return
    }
    // A plugin takes an opaque credential, not a URL.
    if (isPluginKind(data.kind)) return
    const isValid =
      data.kind === 'email'
        ? z.email().safeParse(data.notifyUrl).success
        : z.url().safeParse(data.notifyUrl).success
    if (!isValid) {
      ctx.addIssue({
        code: 'custom',
        message: alertLibT(
          data.kind === 'email' ? 'validation.email' : 'validation.url',
        ),
        path: ['notifyUrl'],
      })
    }
  })

export type CreateChannelForm = z.infer<typeof createChannelSchema>

export const CHANNEL_DEFAULT_VALUES: CreateChannelForm = {
  name: '',
  kind: 'slack',
  notifyUrl: '',
  pushoverUserKey: '',
  pushoverApiToken: '',
  pagerdutyRoutingKey: '',
  resendApiKey: '',
  resendTo: '',
  resendFrom: '',
  opsgenieApiKey: '',
}

// The single notify_url string the API expects, per kind: Pushover's and
// Resend's credentials get packed into it client-side
// (buildPushoverNotifyUrl/buildResendNotifyUrl), PagerDuty's routing key
// is sent through as-is (it's the whole notify_url for that kind, not a
// URL), every other kind sends the destination field as-is.
export function resolveNotifyUrl(values: CreateChannelForm): string {
  if (values.kind === 'pushover') {
    return buildPushoverNotifyUrl(
      values.pushoverUserKey.trim(),
      values.pushoverApiToken.trim(),
    )
  }
  if (values.kind === 'pagerduty') {
    return values.pagerdutyRoutingKey.trim()
  }
  if (values.kind === 'resend') {
    return buildResendNotifyUrl(
      values.resendApiKey.trim(),
      values.resendTo.trim(),
      values.resendFrom.trim() || undefined,
    )
  }
  if (values.kind === 'opsgenie') {
    return buildOpsgenieNotifyUrl(values.opsgenieApiKey.trim())
  }
  // webpush: every registered browser subscription is the destination,
  // so notify_url is unused server-side; the empty string is valid.
  if (values.kind === 'webpush') {
    return ''
  }
  return values.notifyUrl.trim()
}

// The registry names fields in snake case (the wire and CLI naming); the form keeps camel case.
export const snakeToCamel = (k: string): string =>
  k.replace(/_([a-z])/g, (_, c: string) => c.toUpperCase())
export const camelToSnake = (k: string): string =>
  k.replace(/[A-Z]/g, (c) => `_${c.toLowerCase()}`)
