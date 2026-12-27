import { useTranslation } from 'react-i18next'
import { LayersGlassIcon, RotateCwGlassIcon } from '@thesvg/ui-react'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { NumberStepper } from '@/components/ui/number-stepper'
import {
  useAppProcesses,
  useRetryRelease,
  useScaleProcess,
  type ReleaseStatus,
} from '../queries/appProcesses'
import { Summary } from '@/components/ui/summary'
import { LoadError } from './LoadError'

const RELEASE_VARIANT = {
  pending: 'muted',
  running: 'outline',
  succeeded: 'outline',
  failed: 'destructive',
  skipped: 'muted',
} as const satisfies Record<ReleaseStatus, string>

/** AppProcessesCard scales workers and shows the release command; hidden for web-only apps. */
export function AppProcessesCard({ appName }: { appName: string }) {
  const { t } = useTranslation('appServices', { keyPrefix: 'processes' })
  const { data, isError, error, refetch } = useAppProcesses(appName)
  const scale = useScaleProcess(appName)
  const retry = useRetryRelease(appName)

  if (isError && !data) {
    return (
      <Card>
        <CardHeader>
          <CardTitle className="flex items-center gap-2">
            <LayersGlassIcon className="size-5" aria-hidden />
            {t('title')}
          </CardTitle>
        </CardHeader>
        <CardContent>
          <LoadError error={error} onRetry={() => void refetch()} />
        </CardContent>
      </Card>
    )
  }

  const workers = data?.processes.filter((p) => p.name !== 'web') ?? []
  const release = data?.release
  if (workers.length === 0 && !release) return null

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <LayersGlassIcon className="size-5" aria-hidden />
          {t('title')}
        </CardTitle>
        <CardDescription>{t('description')}</CardDescription>
      </CardHeader>
      <CardContent className="space-y-3">
        {workers.length > 0 ? (
          <ul className="divide-y">
            {workers.map((p) => (
              <li
                key={p.name}
                className="flex flex-wrap items-center justify-between gap-2 py-2"
              >
                <div className="min-w-0 flex-1">
                  <p className="font-mono text-sm font-medium">{p.name}</p>
                  <p className="font-mono text-xs break-words text-muted-foreground">
                    {p.command?.join(' ')}
                  </p>
                </div>
                {p.replicas === 0 ? (
                  <Badge variant="muted">{t('stopped')}</Badge>
                ) : p.running !== undefined ? (
                  <Badge
                    variant={p.running < p.replicas ? 'destructive' : 'outline'}
                  >
                    {t('running', { running: p.running, replicas: p.replicas })}
                  </Badge>
                ) : null}
                <NumberStepper
                  label={t('replicas', { name: p.name })}
                  value={p.replicas}
                  min={0}
                  // The server owns the replica cap and rejects a step past it.
                  max={Number.MAX_SAFE_INTEGER}
                  onChange={(replicas) => {
                    if (!scale.isPending) {
                      scale.mutate({ process: p.name, replicas })
                    }
                  }}
                />
              </li>
            ))}
          </ul>
        ) : null}
        {release ? (
          <div className="space-y-2 border-t pt-3 first:border-t-0 first:pt-0">
            <div className="flex flex-wrap items-center gap-2">
              <span className="text-sm font-medium">{t('release')}</span>
              <Badge variant={RELEASE_VARIANT[release.status]} role="status">
                {t(`status.${release.status}`)}
              </Badge>
              <span className="min-w-0 flex-1 basis-40 font-mono text-xs break-words text-muted-foreground">
                {release.command.join(' ')}
              </span>
              {release.status === 'failed' ? (
                <Button
                  size="sm"
                  writeAction
                  disabled={retry.isPending}
                  onClick={() => retry.mutate()}
                >
                  <RotateCwGlassIcon size="1.4em" aria-hidden />
                  {t('retry')}
                </Button>
              ) : null}
            </div>
            {release.output ? (
              <details open={release.status === 'failed'}>
                <Summary className="text-xs text-muted-foreground">
                  {t('output')}
                </Summary>
                <pre className="mt-1 max-h-48 overflow-auto rounded-md bg-muted p-2 font-mono text-xs whitespace-pre-wrap">
                  {release.output}
                </pre>
              </details>
            ) : null}
          </div>
        ) : null}
      </CardContent>
    </Card>
  )
}

// ref: 6a0f253cb9ef
