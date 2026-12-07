import { useQuery } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { MoonGlassIcon } from '@thesvg/ui-react'
import { appSleepQueryOptions } from '../../queries/appSleep'
import { SettingIndexRow } from '../settingsKit/SettingIndexRow'

/** SleepPointerRow sends people from Resources to the Sleep tab. */
export function SleepPointerRow({ appName }: Readonly<{ appName: string }>) {
  const { t } = useTranslation('sleepHistory')
  const { t: td } = useTranslation('deploys')
  const { t: tk } = useTranslation('settingsKit')
  const navigate = useNavigate()
  const { data, isError } = useQuery({
    ...appSleepQueryOptions(appName),
    staleTime: 15_000,
    retry: false,
  })
  const value = !data
    ? isError
      ? null
      : undefined
    : data.enabled
      ? {
          label: `${tk('chips.on')}, ${td('appSleep.presetMinutes', { count: data.settings.idle_minutes })}`,
          tone: 'success' as const,
        }
      : { label: tk('chips.off'), tone: 'neutral' as const }
  return (
    <div className="overflow-hidden rounded-xl border border-border bg-card">
      <SettingIndexRow
        id="sleepPointer"
        title={tk('titles.sleep')}
        description={t('page.pointer')}
        value={value}
        icon={<MoonGlassIcon className="size-5" />}
        opensDialog={false}
        onOpen={() =>
          void navigate({
            to: '/apps/$name/sleep',
            params: { name: appName },
          })
        }
      />
    </div>
  )
}

// ref: 84f31b3d10cd
