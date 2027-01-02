import { gitHostname } from '../lib/gitHost'
import { gitSettingsPath } from '../lib/gitAccounts'
import { RefreshCwGlassIcon, TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { useEffect } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import { formatDateTime } from '@/lib/formatDate'
import { useIsRoot } from '../hooks/useIsRoot'
import {
  gitSourceKeys,
  useRegisterGitSourceWebhook,
} from '../queries/gitSources'
import { useFixForCheck } from '../queries/fixit'
import type { GitSourceResource } from '../types/gitSource'
import { FixAction } from './fixit/FixAction'
import { GitRepairSection } from './git/GitRepairSection'
import { GitAutoDeployToggle } from './GitAutoDeployToggle'
import { setVisibleInterval } from '../lib/pageVisibility'

function when(iso?: string): string {
  return formatDateTime(iso)
}

const REGISTERING_REFRESH_MS = 2000

type ConnectableProvider = 'gitlab' | 'bitbucket' | 'gitea' | 'azure_devops'

// The provider pages that can reconnect a source whose account is gone.
// Without a known provider the repository host is the only hint.
function reconnectProviders(source: GitSourceResource): ConnectableProvider[] {
  if (source.connection?.provider) return [source.connection.provider]
  const host = new URL(source.repo_url, 'https://x.invalid').hostname
  if (host === 'bitbucket.org') return ['bitbucket']
  if (host.includes('gitlab')) return ['gitlab']
  if (/gitea|forgejo|codeberg/.test(host)) return ['gitea']
  return ['gitlab', 'gitea']
}

// What a missed webhook looks like from the source's side: an unreachable
// webhook address with a Fix, a registration that failed with Register again,
// and when the poller and webhooks were last heard from.
export function GitSourceReliability({
  appName,
  source,
}: Readonly<{ appName: string; source: GitSourceResource }>) {
  const { t } = useTranslation('gitRepos')
  const isRoot = useIsRoot()
  const register = useRegisterGitSourceWebhook(appName)
  const urlFix = useFixForCheck('webhook_public_url')
  const reg = source.webhook_registration
  const poll = source.poll
  const registering = reg?.state === 'registering'
  const queryClient = useQueryClient()
  const permissionProvider =
    source.connection?.provider ??
    (gitHostname(source.repo_url) === 'github.com' ? 'github' : null)

  function reregister() {
    register.mutate(undefined, {
      onSuccess: (r) => {
        if (r.webhook_registration?.state === 'registered') {
          toast.add({
            title: t('reliability.registration.done'),
            type: 'success',
          })
        }
      },
      onError: (e) => {
        toast.add({
          title: t('reliability.registration.failedToast'),
          description: e.message,
          type: 'error',
        })
      },
    })
  }

  useEffect(() => {
    if (!registering) return
    return setVisibleInterval(() => {
      void queryClient.invalidateQueries({
        queryKey: gitSourceKeys.detail(appName),
      })
    }, REGISTERING_REFRESH_MS)
  }, [registering, queryClient, appName])

  return (
    <div className="space-y-2" data-testid="git-source-reliability">
      <GitAutoDeployToggle appName={appName} source={source} />
      <GitRepairSection app={appName} />
      {source.connection &&
      !['ok', 'rate_limited'].includes(source.connection.state) ? (
        <Alert variant="destructive">
          <TriangleAlertGlassIcon
            className="size-6 text-tone-warning"
            aria-hidden="true"
          />
          <AlertDescription className="space-y-2">
            <p>
              {t(`reliability.connection.${source.connection.state}`, {
                label: source.connection.label ?? '',
                defaultValue: t('reliability.connection.needs_reauthorize', {
                  label: source.connection.label ?? '',
                }),
              })}
            </p>
            <div className="flex flex-wrap gap-2">
              {reconnectProviders(source).map((provider) => (
                <Button
                  key={provider}
                  size="sm"
                  render={<a href={gitSettingsPath(provider)} />}
                  nativeButton={false}
                >
                  {t('reliability.connection.reconnect', {
                    provider: t(`connection.providers.${provider}`),
                  })}
                </Button>
              ))}
            </div>
          </AlertDescription>
        </Alert>
      ) : null}
      {source.webhook_url_warning ? (
        <Alert variant="destructive">
          <TriangleAlertGlassIcon
            className="size-6 text-tone-warning"
            aria-hidden="true"
          />
          <AlertDescription className="space-y-2">
            <p>{t(`reliability.urlWarning.${source.webhook_url_warning}`)}</p>
            {urlFix && isRoot ? (
              <FixAction fix={urlFix} />
            ) : (
              <p>{t('reliability.urlFixHint')}</p>
            )}
          </AlertDescription>
        </Alert>
      ) : null}
      {registering ? (
        <p role="status" className="text-xs text-muted-foreground">
          {t('reliability.registration.registering')}
        </p>
      ) : null}
      {reg && (reg.state === 'missing' || reg.state === 'failed') ? (
        <Alert variant="destructive">
          <TriangleAlertGlassIcon
            className="size-6 text-tone-warning"
            aria-hidden="true"
          />
          <AlertDescription className="space-y-2">
            <p data-testid="webhook-state">
              {reg.state === 'missing'
                ? t('reliability.registration.missing')
                : t('reliability.registration.failed', {
                    error: reg.error ?? '',
                  })}
            </p>
            {reg.missing_permission ? (
              <p>
                {t('reliability.registration.grant')}{' '}
                <code className="rounded bg-muted px-1 font-mono text-xs">
                  {reg.missing_permission}
                </code>
              </p>
            ) : null}
            <div className="flex flex-wrap gap-2">
              <Button
                type="button"
                size="sm"
                disabled={register.isPending}
                onClick={reregister}
              >
                <RefreshCwGlassIcon className="size-5" aria-hidden="true" />
                {register.isPending
                  ? t('reliability.registration.registering')
                  : t('reliability.registration.repair')}
              </Button>
              {reg.missing_permission && permissionProvider ? (
                <Button
                  size="sm"
                  variant="outline"
                  render={<a href={gitSettingsPath(permissionProvider)} />}
                  nativeButton={false}
                >
                  {t('reliability.registration.openSettings')}
                </Button>
              ) : null}
            </div>
          </AlertDescription>
        </Alert>
      ) : null}
      {reg?.state === 'found' ? (
        <p
          data-testid="webhook-state"
          className="text-xs text-muted-foreground"
        >
          <span className="font-medium text-foreground">
            {t('reliability.registration.found')}
          </span>{' '}
          {t('reliability.registration.foundHint')}
        </p>
      ) : null}
      {reg?.state === 'registered' ? (
        <div className="flex flex-wrap items-center gap-2">
          <p className="text-xs text-muted-foreground">
            {t('reliability.registration.registered')}
          </p>
          <Button
            type="button"
            size="sm"
            variant="outline"
            disabled={register.isPending}
            onClick={reregister}
          >
            <RefreshCwGlassIcon className="size-5" aria-hidden="true" />
            {register.isPending
              ? t('reliability.registration.registering')
              : t('reliability.registration.reregister')}
          </Button>
        </div>
      ) : null}
      {poll ? (
        <p className="text-xs text-muted-foreground">
          {poll.enabled
            ? poll.last_polled_at
              ? t('reliability.poll.last', { time: when(poll.last_polled_at) })
              : t('reliability.poll.never')
            : t('reliability.poll.disabled')}{' '}
          {poll.last_webhook_at
            ? t('reliability.poll.lastWebhook', {
                time: when(poll.last_webhook_at),
              })
            : t('reliability.poll.noWebhook')}
          {poll.error
            ? ` ${t('reliability.poll.error', {
                // The stored cause tag is for the server; the card above explains it.
                error: poll.error.replace(/^\[[a-z_]+\] /, ''),
              })}`
            : ''}
        </p>
      ) : null}
    </div>
  )
}
