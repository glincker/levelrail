import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { Skeleton } from '@/components/ui/skeleton'
import { SettingsSection } from '../../settingsKit/SettingsSection'

/** Keeps a section's title and anchor on screen while its data loads or after it fails. */
export function PendingSection({
  id,
  icon,
  title,
  failed,
}: {
  id: string
  icon: ReactNode
  title: string
  failed: boolean
}) {
  const { t } = useTranslation('settingsSections')
  return (
    <SettingsSection id={id} icon={icon} title={title}>
      {failed ? (
        <p role="alert" className="px-4 py-3 text-sm text-destructive">
          {t('general.loadError')}
        </p>
      ) : (
        <div aria-hidden="true" className="px-4 py-3">
          <Skeleton className="h-4 w-48" />
        </div>
      )}
    </SettingsSection>
  )
}
