import { afterAll, expect, it } from 'vitest'
import i18n from '../i18n'
import { labelOf } from '../lib/labelOf'
import { CHANNEL_KIND_LABEL, channelKindLabel } from './notificationChannelKind'

afterAll(() => i18n.changeLanguage('en'))

it('translates the word kinds and leaves product names alone', async () => {
  await i18n.loadNamespaces('integrations')
  expect(channelKindLabel('generic')).toBe('Generic webhook')

  await i18n.changeLanguage('de')
  expect(channelKindLabel('email')).toBe('E-Mail')
  expect(labelOf(CHANNEL_KIND_LABEL, 'generic')).toBe('Allgemeiner Webhook')
  expect(channelKindLabel('slack')).toBe('Slack')
})
