import type { TFunction } from 'i18next'

const UPGRADE_STATE_KEYS: Record<string, string> = {
  failed: 'items.majorUpgradeFailedDetail',
  rollback_refused: 'items.majorUpgradeRefusedDetail',
  stopped: 'items.majorUpgradeStoppedDetail',
}

// Copy for failed backups, major upgrades and dead event webhooks, built from params only.
export function failureCopy(
  kind:
    | 'service_backup_failed'
    | 'database_major_upgrade_failed'
    | 'event_webhook_dead'
    | 'webhook_rejected',
  subject: string,
  params: Record<string, string>,
  t: TFunction<'attention'>,
): { title: string; detail: string } {
  if (kind === 'webhook_rejected') {
    return {
      title: t('items.webhookRejectedTitle', { name: params.app ?? subject }),
      detail: t('items.webhookRejectedDetail'),
    }
  }
  if (kind === 'event_webhook_dead') {
    return {
      title: t('items.eventWebhookDeadTitle', {
        name: params.name ?? subject,
      }),
      detail: t('items.eventWebhookDeadDetail', {
        count: Number.parseInt(params.count ?? '1', 10) || 1,
      }),
    }
  }
  if (kind === 'database_major_upgrade_failed') {
    return {
      title: t('items.majorUpgradeTitle', { name: subject }),
      detail: t(
        UPGRADE_STATE_KEYS[params.state ?? ''] ??
          'items.majorUpgradeFailedDetail',
      ),
    }
  }
  const mail = params.source === 'mail'
  return {
    title: t(
      mail ? 'items.mailBackupFailedTitle' : 'items.composeBackupFailedTitle',
      { name: subject },
    ),
    detail: t(
      mail ? 'items.mailBackupFailedDetail' : 'items.composeBackupFailedDetail',
    ),
  }
}

// ref: e2aaa1a3905f
