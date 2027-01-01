import { lazy, Suspense } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { RefreshCwGlassIcon } from '@thesvg/ui-react'
import type { DeployFailure } from '../types/deployFailure'
import {
  failureActionFor,
  fixActionFor,
  isUnknownFailure,
} from '../lib/failureActions'
import { formatBytes } from '../lib/format'
import { useRedeployApp } from '../hooks/useRedeployApp'
import { appDetailQueryOptions, useUpdateApp } from '../queries/apps'
import { useResourceRecommendation } from '../queries/resourceRecommendation'
import { useGitSource } from '../queries/gitSources'
import { useRebuildApp } from '../queries/rebuildApp'
import { HealthCheckFix } from './HealthCheckFix'
import { TryInSandbox } from './sandboxEntry/TryInSandbox'
import { Button } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'

const RegistryLoginFix = lazy(() =>
  import('./deployDetail/RegistryLoginFix').then((m) => ({
    default: m.RegistryLoginFix,
  })),
)

const FreeDiskFix = lazy(() =>
  import('./deployDetail/FreeDiskFix').then((m) => ({
    default: m.FreeDiskFix,
  })),
)

// Builds and pushes run on this server, so only other stages follow the app's node.
const BUILD_STEPS = new Set(['building', 'pushing'])

// A failed build of a git app retries by rebuilding; redeploying would run the old image.
function DiskFix({
  appName,
  image,
  failure,
}: {
  appName: string
  image: string
  failure: DeployFailure
}) {
  const buildFailed = BUILD_STEPS.has(failure.failing_step ?? '')
  const redeploy = useRedeployApp(appName, image, {
    rerunOf: failure.deploy_id,
  })
  const rebuild = useRebuildApp(appName)
  const { data: gitSource } = useGitSource(appName)
  return (
    <FreeDiskFix
      appName={appName}
      buildFailed={buildFailed}
      onRetry={() => {
        if (!buildFailed || !gitSource) {
          redeploy.redeploy()
          return
        }
        rebuild.mutate(
          { noCache: false, rerunOf: failure.deploy_id },
          {
            onError: (error) =>
              toast.add({ title: error.message, type: 'error' }),
          },
        )
      }}
    />
  )
}

// The suggested limit comes from the server's advisor; no button without a raise.
function MemoryFix({
  appName,
  image,
  deployId,
}: {
  appName: string
  image: string
  deployId: string
}) {
  const { t } = useTranslation('gitBuild')
  const { data: app } = useQuery(appDetailQueryOptions(appName))
  const { data: advice } = useResourceRecommendation(appName)
  const update = useUpdateApp(appName)
  const redeploy = useRedeployApp(appName, image, { rerunOf: deployId })
  const memory = advice?.memory
  if (
    !app ||
    memory?.action !== 'raise' ||
    memory.suggested_limit <= memory.current_limit
  ) {
    return null
  }
  const pending = update.isPending || redeploy.isPending
  return (
    <Button
      type="button"
      size="xs"
      disabled={pending}
      onClick={() => {
        update.mutate(
          {
            name: app.name,
            resources: {
              ...app.resources,
              memory_bytes: memory.suggested_limit,
            },
          },
          { onSuccess: redeploy.redeploy },
        )
      }}
    >
      {pending
        ? t('failureActions.raisingMemory')
        : t('failureActions.raiseMemory', {
            value: formatBytes(memory.suggested_limit),
          })}
    </Button>
  )
}

function RetryButton({ appName, image }: { appName: string; image: string }) {
  const { t } = useTranslation('gitBuild')
  const retry = useRedeployApp(appName, image)
  return (
    <Button
      type="button"
      variant="outline"
      size="xs"
      disabled={retry.isPending}
      onClick={retry.redeploy}
    >
      <RefreshCwGlassIcon size="1.4em" aria-hidden="true" />
      {t('failureActions.retry')}
    </Button>
  )
}

/** DeployFailureActions gives every failure code a link to its fix; an unmatched failure also gets Retry. */
export function DeployFailureActions({
  failure,
  appName,
  image,
  alwaysRetry = false,
}: {
  failure: DeployFailure
  appName: string
  image?: string
  /** Offer Retry for a known code too, where no other retry sits beside it. */
  alwaysRetry?: boolean
}) {
  const { t } = useTranslation('gitBuild')
  const action = failureActionFor(failure.code, appName, failure.deploy_id)
  if (!action) return null
  const fixes = failure.fixes ?? []
  return (
    <span className="mt-1 flex flex-wrap items-center gap-2">
      <a
        href={action.href}
        className="text-xs underline underline-offset-2 hover:text-foreground focus-visible:outline-2 focus-visible:outline-offset-2"
      >
        {t(`failureActions.${action.labelKey}`)}
      </a>
      {(alwaysRetry || isUnknownFailure(failure.code)) && image ? (
        <RetryButton appName={appName} image={image} />
      ) : null}
      {failure.code === 'registry_auth_failed' ||
      failure.code === 'image_pull_failed' ||
      failure.code === 'registry_rate_limited' ? (
        <Suspense fallback={null}>
          <RegistryLoginFix
            appName={appName}
            image={image}
            code={failure.code}
            rerunOf={failure.deploy_id}
          />
        </Suspense>
      ) : null}
      {failure.code === 'disk_full' && image ? (
        <Suspense fallback={null}>
          <DiskFix appName={appName} image={image} failure={failure} />
        </Suspense>
      ) : null}
      {failure.code === 'oom_killed' && image ? (
        <MemoryFix
          appName={appName}
          image={image}
          deployId={failure.deploy_id}
        />
      ) : null}
      {image && !BUILD_STEPS.has(failure.failing_step ?? '') ? (
        <TryInSandbox image={image} />
      ) : null}
      <HealthCheckFix
        code={failure.code}
        appName={appName}
        deployId={failure.deploy_id}
      />
      {fixes.length > 0 ? (
        <ul
          aria-label={t('failureActions.matchedFixes')}
          className="basis-full space-y-1 text-xs"
        >
          {fixes.map((fix) => {
            const link = fixActionFor(fix.target, appName)
            return (
              <li
                key={`${fix.code}-${fix.kind}`}
                className="flex flex-wrap items-center gap-2"
              >
                <span className="text-muted-foreground">{fix.hint}</span>
                {fix.kind === 'rerun' && image ? (
                  <RetryButton appName={appName} image={image} />
                ) : null}
                {link ? (
                  <a
                    href={link.href}
                    className="underline underline-offset-2 hover:text-foreground focus-visible:outline-2 focus-visible:outline-offset-2"
                  >
                    {t(`failureActions.${link.labelKey}`)}
                  </a>
                ) : null}
              </li>
            )
          })}
        </ul>
      ) : null}
    </span>
  )
}
