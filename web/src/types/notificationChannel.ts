// Wire types for the notification-channel resource, matching
// internal/api/notification_channels.go's notificationChannelResource.

export type BuiltinNotificationChannelKind =
  | 'generic'
  | 'slack'
  | 'discord'
  | 'telegram'
  | 'email'
  | 'pushover'
  | 'pagerduty'
  | 'teams'
  | 'resend'
  | 'ntfy'
  | 'gotify'
  | 'mattermost'
  | 'lark'
  | 'rocketchat'
  | 'opsgenie'
  | 'webex'
  | 'googlechat'
  | 'matrix'
  | 'zulip'
  | 'webpush'

// A plugin channel is `plugin:<name>` of an installed notification plugin.
export type NotificationChannelKind =
  BuiltinNotificationChannelKind | `plugin:${string}`

export interface NotificationChannel {
  id: string
  name: string
  kind: NotificationChannelKind
  notify_url: string
  enabled: boolean
  // Slack/Discord-only opt-in: real Approve/Deny buttons on a deploy
  // approval message. has_interactive_secret is true once a secret is
  // stored; the secret itself is write-only and never echoed back.
  interactive_approvals: boolean
  has_interactive_secret: boolean
  // Opt-in link-only notice when a CLI login is waiting for approval.
  notify_device_login: boolean
  // Opt-in link-only notice when a pending CLI login expires unapproved.
  notify_device_login_expired: boolean
  // Custom message text with {{app}} style variables, empty for the default.
  message_template?: string
  // Empty when the channel is not limited to one project.
  project_id?: string
  // Failed deliveries in a row, 0 when the last send worked.
  failing_streak?: number
  created_at: string
  updated_at: string
}

export interface CreateNotificationChannelRequest {
  name: string
  kind: NotificationChannelKind
  notify_url: string
  enabled?: boolean
  // Must be resent on every update while interactive_approvals stays
  // true: this request body is a full replace, matching notify_url's
  // own convention above, not a partial patch.
  interactive_approvals?: boolean
  interactive_secret?: string
  notify_device_login?: boolean
  notify_device_login_expired?: boolean
  message_template?: string
  // The update replaces it: leaving it out clears the channel's project.
  project_id?: string
}

export interface TestNotificationChannelRequest {
  kind: NotificationChannelKind
  notify_url: string
}

// Matches internal/api's notificationDeliveryResource
// (internal/api/notification_channels.go).
export interface NotificationDelivery {
  id: string
  channel_id: string
  trigger: string
  success: boolean
  error?: string
  created_at: string
  // The first failed delivery this row sends again.
  retry_of?: string
}

// A held alert was not sent on purpose, so it must never read as a channel failure.
export type DeliveryOutcome = 'ok' | 'held' | 'failed'

export function deliveryOutcome(d: NotificationDelivery): DeliveryOutcome {
  if (d.success) return 'ok'
  return d.trigger === 'alert-held' ? 'held' : 'failed'
}

// One failed row per event that no attempt has delivered yet; rows are newest first.
export function unrecoveredFailures(
  rows: NotificationDelivery[],
): NotificationDelivery[] {
  const origin = (d: NotificationDelivery) => d.retry_of ?? d.id
  const skip = new Set(rows.filter((d) => d.success).map(origin))
  return rows.filter((d) => {
    if (deliveryOutcome(d) !== 'failed' || skip.has(origin(d))) return false
    skip.add(origin(d))
    return true
  })
}

// Matches the wording of internal/alerting's routed-hold errors.
export function heldReason(error = ''): 'quietHours' | 'rateLimit' | 'other' {
  if (error.includes('quiet hours')) return 'quietHours'
  return error.includes('rate limit') ? 'rateLimit' : 'other'
}
