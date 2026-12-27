import { useTranslation } from 'react-i18next'
import { SegmentedControl } from '@/components/ui/segmented-control'
import { KEY_MODE } from '@/queries/announcementKeys'
import type { RuntimeSetting } from '@/types/runtimeSettings'
import { useSaveAnnouncementSetting } from './useSaveAnnouncementSetting'

type Mode = 'off' | 'security' | 'all'

/** AnnouncementModeControl picks which signed notices are fetched; the choice saves at once. */
export function AnnouncementModeControl({
  settings,
}: {
  settings: RuntimeSetting[]
}) {
  const { t } = useTranslation('announcements')
  const { save, pending } = useSaveAnnouncementSetting()
  const value = settings.find((s) => s.key === KEY_MODE)?.value
  const mode: Mode = value === 'security' || value === 'all' ? value : 'off'
  return (
    <SegmentedControl
      aria-label={t('card.modeLabel')}
      value={mode}
      options={[
        { value: 'off', label: t('card.off') },
        { value: 'security', label: t('card.security') },
        { value: 'all', label: t('card.all') },
      ]}
      disabled={pending}
      onValueChange={(v) => save(KEY_MODE, v)}
    />
  )
}

// ref: d9c1be053417
