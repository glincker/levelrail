import { useTranslation } from 'react-i18next'
import { BellGlassIcon, BellRingGlassIcon } from '@thesvg/ui-react'
import { StatusPill } from '@/components/kit/StatusPill'
import { Button } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import {
  useDefaultAlerts,
  useSetDefaultAlertEnabled,
} from '../../queries/alertDefaults'
import { useRootAnswer } from '../../hooks/useIsRoot'
import { useAbilities } from '@/hooks/useAbilities'

// The seeded platform-wide rule; a per node rule does not exist server side.
const DISK_DEFAULT_KIND = 'node_disk_space'

// One switch for the fleet-wide default rule, shown as a chip in the table header.
export function NodeDiskAlertBar() {
  const { t } = useTranslation('nodePressure')
  const { can } = useAbilities()
  const { root } = useRootAnswer()
  const defaults = useDefaultAlerts()
  const set = useSetDefaultAlertEnabled()
  const rule = defaults.data?.find((r) => r.kind === DISK_DEFAULT_KIND)
  if (!rule) return null
  if (rule.enabled) {
    return (
      <StatusPill
        size="sm"
        tone="neutral"
        label={t('pressure.alertOn')}
        icon={<BellRingGlassIcon size="1.2em" aria-hidden="true" />}
      />
    )
  }
  if (!can('write')) return null
  return (
    <div className="flex flex-wrap items-center gap-2">
      <Button
        variant="outline"
        size="xs"
        disabled={root !== true || set.isPending}
        aria-label={t('pressure.alertBannerNoPct')}
        onClick={() => {
          set.mutate(
            { id: rule.id, enabled: true },
            {
              onSuccess: () =>
                toast.add({
                  title: t('pressure.alertEnabled'),
                  type: 'success',
                }),
              onError: () =>
                toast.add({ title: t('pressure.alertError'), type: 'error' }),
            },
          )
        }}
      >
        <BellGlassIcon size="1.2em" aria-hidden="true" />
        {t('pressure.alertMe')}
      </Button>
      {root === false ? (
        <span className="text-xs text-muted-foreground">
          {t('pressure.alertRootOnly')}
        </span>
      ) : null}
    </div>
  )
}

export default NodeDiskAlertBar

// ref: ef50948b7d8a
