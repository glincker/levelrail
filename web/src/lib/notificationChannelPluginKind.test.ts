import { describe, expect, it } from 'vitest'
import { channelKindLabel } from '../components/notificationChannelKind'
import {
  CHANNEL_DEFAULT_VALUES,
  createChannelSchema,
  destinationForKind,
  resolveNotifyUrl,
} from './notificationChannelForm'

describe('plugin channel kinds', () => {
  const values = {
    ...CHANNEL_DEFAULT_VALUES,
    name: 'Chat',
    kind: 'plugin:chat' as const,
    notifyUrl: 'token-value',
  }

  it('takes an opaque credential and labels the kind by plugin name', () => {
    expect(createChannelSchema.safeParse(values).success).toBe(true)
    expect(resolveNotifyUrl(values)).toBe('token-value')
    expect(channelKindLabel(values.kind)).toBe('chat')
  })

  it('clears the credential when a kind change involves a plugin', () => {
    const saved = { kind: 'slack' as const, notify_url: 'masked' }
    expect(destinationForKind('plugin:chat', 'slack', 'masked', saved)).toBe('')
    expect(destinationForKind('generic', 'plugin:chat', 'tok', saved)).toBe('')
    expect(destinationForKind('plugin:b', 'plugin:chat', 'tok', saved)).toBe('')
    expect(destinationForKind('slack', 'plugin:chat', 'tok', saved)).toBe(
      'masked',
    )
    expect(destinationForKind('discord', 'slack', 'typed', saved)).toBe('typed')
  })

  it('still needs a credential', () => {
    const empty = { ...values, notifyUrl: '' }
    expect(createChannelSchema.safeParse(empty).success).toBe(false)
  })
})
