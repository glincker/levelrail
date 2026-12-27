import type { TFunction } from 'i18next'
import { describe, expect, it } from 'vitest'
import { failureCopy } from './attentionFailureCopy'

const t = ((key: string) => key) as unknown as TFunction<'attention'>

describe('failureCopy', () => {
  it('picks the mail or compose backup text by source', () => {
    expect(
      failureCopy('service_backup_failed', 'post', { source: 'mail' }, t),
    ).toEqual({
      title: 'items.mailBackupFailedTitle',
      detail: 'items.mailBackupFailedDetail',
    })
    expect(
      failureCopy('service_backup_failed', 'shop/db', { source: 'compose' }, t),
    ).toEqual({
      title: 'items.composeBackupFailedTitle',
      detail: 'items.composeBackupFailedDetail',
    })
  })

  it('uses the event webhook text', () => {
    expect(
      failureCopy('event_webhook_dead', 'ewh_1', { name: 'ci', count: '3' }, t),
    ).toEqual({
      title: 'items.eventWebhookDeadTitle',
      detail: 'items.eventWebhookDeadDetail',
    })
  })

  it('uses the rejected webhook text', () => {
    expect(failureCopy('webhook_rejected', 'shop', { app: 'shop' }, t)).toEqual(
      {
        title: 'items.webhookRejectedTitle',
        detail: 'items.webhookRejectedDetail',
      },
    )
  })

  it('names the upgrade outcome, falling back to failed', () => {
    const detail = (state: string) =>
      failureCopy('database_major_upgrade_failed', 'main', { state }, t).detail
    expect(detail('rollback_refused')).toBe('items.majorUpgradeRefusedDetail')
    expect(detail('stopped')).toBe('items.majorUpgradeStoppedDetail')
    expect(detail('')).toBe('items.majorUpgradeFailedDetail')
  })
})
