// The existing mutations behind every fix on the Health page.
import { useQueryClient } from '@tanstack/react-query'
import { useCanDeploy } from '../../hooks/useCanDeploy'
import {
  appKeys,
  useRestartApp,
  useStartApp,
  useStopApp,
  useUpdateApp,
} from '../../queries/apps'
import { useAppSleepActions } from '../../queries/appSleep'
import { useRollbackToDeploy } from '../../queries/deployControl'
import { useRollbackTargets } from '../../queries/deployGate'
import { useProtectedEnvironment } from '../../queries/environments'
import { useHealthPresets } from '../../queries/healthPresets'
import type { AppDetail } from '../../types/appDetail'
import type { AppHealthExplain } from '../../types/healthExplain'

const NS_PER_SECOND = 1_000_000_000

export function useHealthActions(app: AppDetail, explain?: AppHealthExplain) {
  const queryClient = useQueryClient()
  const canDeploy = useCanDeploy()
  const restart = useRestartApp()
  const start = useStartApp()
  const stop = useStopApp()
  const update = useUpdateApp(app.name, { inlineError: true })
  const { wake } = useAppSleepActions(app.name)
  const rollback = useRollbackToDeploy(app.name)
  const { data: targets } = useRollbackTargets(app.name)
  const protectedEnv = useProtectedEnvironment(app)
  const catalog = useHealthPresets()

  const refresh = () =>
    queryClient.invalidateQueries({ queryKey: appKeys.detail(app.name) })
  const after = async (work: Promise<unknown>) => {
    await work
    await refresh()
  }

  // The newest kept release that is not the one that went wrong.
  const target = targets?.find(
    (item) =>
      item.state !== 'gone' &&
      item.present !== false &&
      item.image !== explain?.last_deploy?.image,
  )
  const preset = catalog?.presets.find(
    (item) => item.id === explain?.next_step.preset,
  )

  return {
    canDeploy,
    target,
    preset,
    catalog,
    protected: Boolean(protectedEnv?.protected),
    restart: () => after(restart.mutateAsync(app.name)),
    start: () => after(start.mutateAsync(app.name)),
    stop: () => after(stop.mutateAsync(app.name)),
    wake: () => after(wake.mutateAsync()),
    rollback: (deployId: string) =>
      after(
        rollback.mutateAsync({
          deployId,
          confirm: Boolean(protectedEnv?.protected),
        }),
      ),
    setReadinessPath: (path: string) => {
      const timing = catalog?.readiness
      const current = app.health?.readiness
      return after(
        update.mutateAsync({
          name: app.name,
          health: {
            ...app.health,
            readiness: {
              ...(timing && !current
                ? {
                    interval: timing.interval_seconds * NS_PER_SECOND,
                    timeout: timing.timeout_seconds * NS_PER_SECOND,
                  }
                : {}),
              ...current,
              path,
              tcp: false,
              exec: undefined,
            },
          },
        }),
      )
    },
  }
}

export type HealthActions = ReturnType<typeof useHealthActions>

// ref: 3eff28dd47c4
