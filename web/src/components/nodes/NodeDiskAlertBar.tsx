import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import {
  useDefaultAlerts,
  useSetDefaultAlertEnabled,
} from '../../queries/alertDefaults'
import { useAbilities } from '@/hooks/useAbilities'

// The seeded platform-wide rule; a per node rule does not exist server side.
const DISK_DEFAULT_KIND = 'node_disk_space'

// One switch for the fleet-wide default rule, so it sits above the table, not per row.
export function NodeDiskAlertBar() {
  const { t } = useTranslation('nodePressure')
  const { can } = useAbilities()
  const defaults = useDefaultAlerts()
  const set = useSetDefaultAlertEnabled()
  const rule = defaults.data?.find((r) => r.kind === DISK_DEFAULT_KIND)
  if (!rule) return null
  if (rule.enabled) {
    return (
      <p className="px-1 pb-2 text-xs text-muted-foreground">
        {t('pressure.alertOn')}
      </p>
    )
  }
  if (!can('write')) return null
  return (
    <div className="flex flex-wrap items-center gap-2 px-1 pb-2">
      <Button
        variant="outline"
        size="xs"
        disabled={set.isPending}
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
        {t('pressure.alertMe')}
      </Button>
      <span className="text-xs text-muted-foreground">
        {t('pressure.alertBannerNoPct')}
      </span>
    </div>
  )
}

export default NodeDiskAlertBar

// ref: ef50948b7d8a
