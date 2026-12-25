import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { useIsRoot } from '@/hooks/useIsRoot'
import { useRuntimeSettings } from '@/queries/runtimeSettings'
import { RuntimeSettingRow } from '../settings/RuntimeSettingRow'
import type { BuildSettings } from './buildSettingsForm'
import { useBuildSettings } from './queries'

const TRANSFER_KEY = 'build.transfer_mode'

const REASONS = [
  'registry_off',
  'transfer_off',
  'registry_key',
  'registry_starting',
] as const

export function PlatformsField({
  appName,
  settings,
  checked,
  onChange,
}: {
  appName: string
  settings: BuildSettings
  checked: boolean
  onChange: (checked: boolean) => void
}) {
  const { t } = useTranslation('gitSource')
  const query = useBuildSettings(appName)
  if ((settings.platform_choices ?? []).length === 0) return null
  const blocked = settings.platforms_blocked
  const reason = REASONS.find((r) => r === blocked) ?? 'registry_starting'
  return (
    <div className="space-y-2">
      <label className="flex items-start gap-2 text-sm">
        <input
          type="checkbox"
          className="mt-0.5 size-4 accent-primary"
          checked={checked}
          disabled={!!blocked && !checked}
          aria-describedby="bs-platforms-hint"
          onChange={(e) => onChange(e.target.checked)}
        />
        <span>
          {t('buildSettings.platforms')}
          <span
            id="bs-platforms-hint"
            className="block text-xs text-muted-foreground"
          >
            {t('buildSettings.platformsHint')}
          </span>
        </span>
      </label>
      {blocked && (
        <div className="space-y-2 rounded-md border p-3" role="status">
          <p className="text-xs">
            {t(`buildSettings.platformsBlocked.${reason}`)}
          </p>
          {reason === 'transfer_off' && <TransferSetting />}
          <div className="flex flex-wrap gap-2">
            {reason === 'registry_off' && (
              <Button size="sm" render={<Link to="/settings/registry" />}>
                {t('buildSettings.platformsSetUp')}
              </Button>
            )}
            <Button
              size="sm"
              variant="outline"
              disabled={query.isFetching}
              onClick={() => void query.refetch()}
            >
              {t('buildSettings.platformsRecheck')}
            </Button>
          </div>
        </div>
      )}
    </div>
  )
}

function TransferSetting() {
  const canEdit = useIsRoot()
  const runtime = useRuntimeSettings([TRANSFER_KEY])
  const setting = runtime.data?.settings.find((s) => s.key === TRANSFER_KEY)
  return setting ? (
    <RuntimeSettingRow setting={setting} canEdit={canEdit} plain />
  ) : null
}

// ref: 92d383297ef8
