import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { useDiscoverAppHealth } from '../../queries/healthDiscovery'
import { FixButton } from '../settingsKit/FixButton'
import type { HealthActions } from './useHealthActions'

/** Probes common paths, then offers the one that answered. */
export function DetectProbe({
  app,
  current,
  actions,
}: Readonly<{ app: string; current?: string; actions: HealthActions }>) {
  const { t } = useTranslation('settingsKit')
  const discover = useDiscoverAppHealth()
  const found = discover.data?.found
  return (
    <span className="inline-flex flex-wrap items-center gap-2">
      <Button
        type="button"
        size="sm"
        variant="outline"
        disabled={discover.isPending}
        onClick={() => discover.mutate(app)}
      >
        {discover.isPending
          ? t('healthPage.action.detecting')
          : t('healthPage.action.detect')}
      </Button>
      {found ? (
        <FixButton
          label={t('healthPage.action.preset', { path: found })}
          effect={t('healthPage.action.presetEffect', { path: found })}
          active={found !== current}
          onFix={() => actions.setReadinessPath(found)}
        />
      ) : null}
      {discover.data && !found ? (
        <span role="status" className="text-xs text-muted-foreground">
          {t('healthPage.action.detectNone')}
        </span>
      ) : null}
      {discover.isError ? (
        <span role="alert" className="text-xs text-destructive">
          {discover.error.message}
        </span>
      ) : null}
    </span>
  )
}

// ref: 5467a86c6da2
