import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { ApiErrorAlert } from '@/components/ApiErrorAlert'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Skeleton } from '@/components/ui/skeleton'
import { Switch } from '@/components/ui/switch'
import {
  useRuntimeSettings,
  useResetRuntimeSetting,
} from '@/queries/runtimeSettings'
import {
  ANNOUNCEMENT_SETTING_KEYS,
  KEY_INTERVAL,
  KEY_MODE,
  KEY_NEWSLETTER,
  KEY_URL,
} from '@/queries/announcementKeys'
import type { RuntimeSetting } from '@/types/runtimeSettings'
import { AnnouncementModeControl } from './AnnouncementModeControl'
import { useSaveAnnouncementSetting } from './useSaveAnnouncementSetting'

export const ANNOUNCEMENTS_CARD_ID = 'announcements'

const ROW =
  'grid items-center gap-3 sm:grid-cols-[minmax(0,14rem)_minmax(0,1fr)]'

function find(list: RuntimeSetting[], key: string) {
  return list.find((s) => s.key === key)
}

// Opt-in for the signed feed. Off fetches nothing; the privacy text below the
// choice says exactly what a fetch reveals.
export function AnnouncementsCard() {
  const { t } = useTranslation('announcements')
  const q = useRuntimeSettings(ANNOUNCEMENT_SETTING_KEYS)
  const { save, pending } = useSaveAnnouncementSetting()
  const reset = useResetRuntimeSetting()
  const [url, setUrl] = useState<string | null>(null)

  if (q.isPending) {
    return <Skeleton className="h-40 w-full" aria-hidden="true" />
  }
  if (q.isError) return <ApiErrorAlert error={q.error} />

  const list = q.data.settings
  const urlSetting = find(list, KEY_URL)
  const newsletter = find(list, KEY_NEWSLETTER)?.value !== false
  const interval = String(find(list, KEY_INTERVAL)?.value ?? '')
  const shownUrl = url ?? String(urlSetting?.value ?? '')

  return (
    <div className="space-y-5">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <p className="min-w-0 flex-1 basis-56 text-sm text-muted-foreground">
          {t('card.description')}
        </p>
        <Button
          size="sm"
          variant="outline"
          render={<Link to="/settings/announcements" />}
        >
          {t('card.viewAll')}
        </Button>
      </div>

      <div className={ROW}>
        <span className="text-sm font-medium">{t('card.mode')}</span>
        <AnnouncementModeControl settings={list} />
        <span className="text-sm font-medium">{t('card.newsletter')}</span>
        <label className="flex items-center gap-2 text-sm text-muted-foreground">
          <Switch
            size="sm"
            checked={newsletter}
            disabled={pending || find(list, KEY_MODE)?.value !== 'all'}
            aria-label={t('card.newsletter')}
            onCheckedChange={(v) => save(KEY_NEWSLETTER, v)}
          />
          {t('card.newsletterHint')}
        </label>
      </div>

      <section className="space-y-1.5">
        <h3 className="text-sm font-medium">{t('card.reveals')}</h3>
        <p className="text-sm text-muted-foreground">{t('card.revealsBody')}</p>
      </section>

      <section className="space-y-3 border-t border-border pt-4">
        <h3 className="text-sm font-medium">{t('card.advanced')}</h3>
        <form
          className={ROW}
          onSubmit={(e) => {
            e.preventDefault()
            save(KEY_URL, shownUrl.trim(), () => setUrl(null))
          }}
        >
          <label htmlFor="announcements-url" className="text-sm font-medium">
            {t('card.url')}
          </label>
          <div className="space-y-1">
            <div className="flex flex-wrap gap-2">
              <Input
                id="announcements-url"
                type="url"
                inputMode="url"
                value={shownUrl}
                aria-describedby="announcements-url-hint"
                className="min-w-0 flex-1 basis-48"
                onChange={(e) => setUrl(e.target.value)}
              />
              <Button
                type="submit"
                size="sm"
                disabled={pending || url === null}
              >
                {t('card.save')}
              </Button>
              <Button
                type="button"
                size="sm"
                variant="ghost"
                disabled={reset.isPending || urlSetting?.source !== 'saved'}
                onClick={() =>
                  reset.mutate(
                    { key: KEY_URL },
                    { onSuccess: () => setUrl(null) },
                  )
                }
              >
                {t('card.reset')}
              </Button>
            </div>
            <p
              id="announcements-url-hint"
              className="text-xs text-muted-foreground"
            >
              {t('card.urlHint')}
            </p>
          </div>
          <span className="text-sm font-medium">{t('card.interval')}</span>
          <p className="text-sm text-muted-foreground">
            <code className="font-mono">{interval}</code>{' '}
            {t('card.intervalHint')}
          </p>
        </form>
      </section>
    </div>
  )
}
