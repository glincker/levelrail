import { Link } from '@tanstack/react-router'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import {
  announcementBannerQueryOptions,
  useAnnouncementAction,
} from '@/queries/announcements'
import { ShellNotice } from '@/components/shell/banners/ShellNotice'
import { AnnouncementText } from './AnnouncementText'

// Shell notice for the critical announcement. The API decides whether it
// can be dismissed; the only action is the internal route to Settings > Updates.
export function AnnouncementBanner() {
  const { t } = useTranslation('announcements')
  const { data } = useQuery(announcementBannerQueryOptions())
  const snooze = useAnnouncementAction('snooze')
  const dismiss = useAnnouncementAction('dismiss')
  const item = data?.[0]
  if (!item) return null
  return (
    <ShellNotice
      kind="announcement"
      instance={item.id}
      tone="danger"
      icon={<TriangleAlertGlassIcon />}
      text={`${t('banner.label')}: ${item.title}`}
      dismissLabel={t('page.dismiss')}
      onDismiss={
        item.dismissible
          ? () => {
              if (!dismiss.isPending) dismiss.mutate(item.id)
            }
          : undefined
      }
      action={
        <Button
          size="sm"
          className="shrink-0"
          render={<Link to="/settings/updates" />}
        >
          {t('banner.upgrade')}
        </Button>
      }
      details={
        <>
          <AnnouncementText
            text={item.body}
            firstOnly
            className="line-clamp-2"
          />
          <Button
            type="button"
            size="sm"
            variant="outline"
            disabled={snooze.isPending}
            aria-label={t('banner.snoozeLabel', { title: item.title })}
            onClick={() => snooze.mutate(item.id)}
          >
            {t('banner.snooze')}
          </Button>
        </>
      }
    />
  )
}
