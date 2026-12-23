import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useQuery } from '@tanstack/react-query'
import { ApiError } from '../../lib/apiError'
import { SAMPLE_APP, firstAppAddress } from '../../lib/firstApp'
import { buildFirstRun } from '../../lib/firstRunSteps'
import { isLanHost } from '../../lib/urlReachability'
import { healthCheckFrom } from '../../lib/healthCheckDefaults'
import { useIsRoot } from '../../hooks/useIsRoot'
import { useCreateApp } from '../../queries/apps'
import { appNetworkQueryOptions } from '../../queries/appNetwork'
import { appUrlsQueryOptions } from '../../queries/appUrls'
import { httpsStatusQueryOptions } from '../../queries/httpsStatus'
import { systemDoctorAttentionQueryOptions } from '../../queries/systemDoctor'
import { nextRunState } from '../../lib/firstRunNextSteps'
import { useSetupGuide } from '../../queries/setupGuide'
import { FirstRunNextCard } from './FirstRunNextCard'
import { FirstRunStrip } from './FirstRunStrip'
import { useFirstAppPolling } from './useFirstAppPolling'
import { useDomainUrl } from '../overview/useAppUrl'

const HTTP_CONFLICT = 409

/** FirstRunStripLive wires the strip to the doctor, HTTPS and app queries and deploys the sample app. */
export function FirstRunStripLive({
  onStarted,
  onDone,
}: {
  onStarted: () => void
  onDone: () => void
}) {
  const { t } = useTranslation('getStarted')
  const isRoot = useIsRoot()
  const createApp = useCreateApp()
  const [mountedAt] = useState(() => Date.now())
  const { app, phase } = useFirstAppPolling(mountedAt)
  const name = app?.name ?? ''
  const { data: guide } = useSetupGuide()
  const { data: network } = useQuery({
    ...appNetworkQueryOptions(name),
    enabled: phase === 'live',
  })
  const { data: urls } = useQuery({
    ...appUrlsQueryOptions(name),
    enabled: phase === 'live',
  })
  const { data: https } = useQuery({
    ...httpsStatusQueryOptions(),
    enabled: isRoot,
    retry: false,
  })
  const { data: doctor, isError: doctorFailed } = useQuery({
    ...systemDoctorAttentionQueryOptions(),
    enabled: isRoot,
    retry: false,
  })
  const toUrl = useDomainUrl()
  const address = app
    ? firstAppAddress(
        app,
        network,
        urls,
        window.location.hostname,
        https?.state === 'issued',
        toUrl,
      )?.url
    : undefined
  const model = useMemo(
    () =>
      buildFirstRun({
        doctor,
        https,
        app,
        phase,
        address,
        sampleName: SAMPLE_APP.name,
        serverNote: !isRoot
          ? { state: 'todo', detail: t('strip.steps.server.adminOnly') }
          : doctorFailed
            ? { state: 'attention', detail: t('strip.steps.server.error') }
            : undefined,
        lanHost: isLanHost(window.location.hostname)
          ? window.location.hostname
          : undefined,
      }),
    [doctor, doctorFailed, isRoot, t, https, app, phase, address],
  )

  function deploy() {
    createApp.mutate(
      {
        name: SAMPLE_APP.name,
        image: SAMPLE_APP.image,
        port: SAMPLE_APP.port,
        health: healthCheckFrom(true, SAMPLE_APP.readinessPath),
      },
      {
        onSuccess: onStarted,
        onError: (err) => {
          if (err instanceof ApiError && err.status === HTTP_CONFLICT) {
            onStarted()
          }
        },
      },
    )
  }

  const conflict =
    createApp.error instanceof ApiError &&
    createApp.error.status === HTTP_CONFLICT
  return (
    <div className="space-y-3">
      <FirstRunStrip
        model={model}
        onDeploy={deploy}
        deploying={createApp.isPending}
        error={
          createApp.error && !conflict ? createApp.error.message : undefined
        }
        onContinue={model.live ? onDone : undefined}
      />
      {model.live && app ? (
        <FirstRunNextCard name={app.name} state={nextRunState(app, guide)} />
      ) : null}
    </div>
  )
}
