import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { APP_POLL_INTERVAL_MS } from '../../lib/firstApp'
import { appListQueryOptions } from '../../queries/apps'
import { useDomainCheck } from '../../queries/domainCheck'
import { ingressSettingsQueryOptions } from '../../queries/domains'
import { httpsStatusQueryOptions } from '../../queries/httpsStatus'
import { marketplaceQueryOptions } from '../../queries/pluginMarketplace'
import { useExtensionInstalls } from './extensionInstalls'
import { useOnboardingFlow } from './onboardingContext'
import {
  INTENT_PATHS,
  placeOnPath,
  type OnboardingStepId,
} from './onboardingSteps'

export type TaskState = 'running' | 'done' | 'failed'

export interface SetupTask {
  id: string
  label: string
  state: TaskState
  step: OnboardingStepId
}

const INSTALL_STATES = {
  pending: 'running',
  success: 'done',
  error: 'failed',
} as const

/** useSetupTasks lists what was started here and may still be running, each with the step it belongs to. */
export function useSetupTasks(): SetupTask[] {
  const { t } = useTranslation('onboarding')
  const { run, intent } = useOnboardingFlow()
  const apps = useQuery({
    ...appListQueryOptions(),
    enabled: run.app !== undefined,
    refetchInterval: (q) => {
      const variant = (q.state.data ?? []).find((a) => a.name === run.app?.name)
        ?.status.variant
      return variant === 'success' || variant === 'destructive'
        ? false
        : APP_POLL_INTERVAL_MS
    },
  })
  const domain = useQuery({ ...ingressSettingsQueryOptions(), retry: false })
    .data?.apps_base_domain
  const dns = useDomainCheck('', domain ? `app.${domain}` : '')
  const https = useQuery({ ...httpsStatusQueryOptions(), retry: false }).data
  const installs = useExtensionInstalls()
  // Only reads the names the extensions step already fetched.
  const catalog = useQuery({ ...marketplaceQueryOptions(), enabled: false })

  const tasks: SetupTask[] = []
  if (run.app) {
    const variant = apps.data?.find((a) => a.name === run.app?.name)?.status
      .variant
    tasks.push({
      id: 'app',
      label: t('tray.app', { name: run.app.name }),
      state:
        variant === 'success'
          ? 'done'
          : variant === 'destructive'
            ? 'failed'
            : 'running',
      step: 'live',
    })
  }
  if (domain && dns.data)
    tasks.push({
      id: 'dns',
      label: t('tray.dns', { domain }),
      state: dns.data.status === 'connected' ? 'done' : 'running',
      step: 'address',
    })
  if (https && https.state !== 'off')
    tasks.push({
      id: 'https',
      label: t('tray.https'),
      state:
        https.state === 'issued'
          ? 'done'
          : https.state === 'failed'
            ? 'failed'
            : 'running',
      step: 'address',
    })
  for (const install of installs)
    tasks.push({
      id: `extension-${install.id}`,
      label: t('tray.extension', {
        name:
          catalog.data?.entries.find((e) => e.id === install.id)?.name ??
          install.id,
      }),
      state: INSTALL_STATES[install.status],
      step: 'extensions',
    })
  // Another answer to the first question can leave out the step a task belongs to.
  return tasks.filter(
    (task) => placeOnPath(INTENT_PATHS[intent], task.step) !== undefined,
  )
}

// ref: 0c670c267e14
