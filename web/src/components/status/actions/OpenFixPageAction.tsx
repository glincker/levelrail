import { useRouter } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import type { FixActionProps } from './shared'

const LABEL_KEY: Record<string, string> = {
  smoke_failed: 'smoke',
  stack_apply_failed: 'stack',
  publish_lock_waiting: 'publishLock',
  node_reboot_pending: 'reboot',
  offline_drive_stale: 'drive',
  lan_address_moved: 'address',
  disk_unused_space: 'disk',
  wal_ship_failing: 'drive',
  forge_status_failing: 'repo',
  autoscale_stuck: 'scale',
  restore_failed: 'restore',
  move_failed: 'move',
  auto_promote_failed: 'promote',
  mail_stuck: 'mail',
}

// These need a human judgment, so the button goes to the page where it is made.
export function OpenFixPageAction({ feed }: FixActionProps) {
  const { t } = useTranslation('wireActions')
  const router = useRouter()
  // A reboot of this server is scheduled on the security page, not its own.
  const key = feed.link === '/security' ? 'security' : LABEL_KEY[feed.kind]
  if (!key || !feed.link) return null
  return (
    <Button
      size="sm"
      aria-label={t('open.label', {
        action: t(`open.${key}`),
        name: feed.subject,
      })}
      onClick={() => {
        // The link may carry a query string, which history.push keeps.
        router.history.push(feed.link)
      }}
    >
      {t(`open.${key}`)}
    </Button>
  )
}

// ref: 24fd6e59bc60
