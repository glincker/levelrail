// Which chat service an incoming webhook URL belongs to, by exact host and path.
export function chatWebhookKind(value: string): 'slack' | 'discord' | null {
  let url: URL
  try {
    url = new URL(value.trim())
  } catch {
    return null
  }
  if (url.hostname === 'hooks.slack.com') return 'slack'
  const discord =
    url.hostname === 'discord.com' || url.hostname === 'discordapp.com'
  return discord && url.pathname.startsWith('/api/webhooks/') ? 'discord' : null
}

// ref: b2c263fad898
