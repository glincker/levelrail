import { Suspense, lazy } from 'react'
import { useTranslation } from 'react-i18next'
import { ExternalLinkGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import type { AppDetail } from '../types/appDetail'
import type { GitSourceResource } from '../types/gitSource'
import { TRIGGER_MODES } from '../lib/gitSourceForm'
import { isSshRepoUrl } from '../lib/gitSshUrl'
import { gitRepoWebUrl } from '../lib/gitRepoWebUrl'
import { GitAccessValidate } from './GitAccessValidate'
import { GitSourceBuildArgs } from './GitSourceBuildArgs'
import { GitBuildSettings } from './GitBuildSettings'
import { GitSourceCopyField } from './GitSourceCopyField'
import { RotateWebhookSecretDialog } from './RotateWebhookSecretDialog'
import { formatDateTime } from '@/lib/formatDate'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { LevelrailLoader } from '@/components/ui/levelrail-loader'
import { serverUrl, useServerBase } from '../lib/serverAddress'

// Lazy: the reliability panel only shows for connected sources, so keep it out of the source route chunk.
const GitSourceReliability = lazy(() =>
  import('./GitSourceReliability').then((m) => ({
    default: m.GitSourceReliability,
  })),
)

// Lazy: the submodule and LFS toggles are rarely changed, keep them out of the route chunk.
const GitFetchExtrasToggle = lazy(() =>
  import('./GitFetchExtrasToggle').then((m) => ({
    default: m.GitFetchExtrasToggle,
  })),
)

// Lazy: only SSH repo URLs need the deploy key section.
const GitSshKeySection = lazy(() =>
  import('./GitSshKeySection').then((m) => ({ default: m.GitSshKeySection })),
)

export function GitSourceConnectedView({
  app,
  source,
  disconnecting,
  onEdit,
  onDisconnect,
}: {
  app: AppDetail
  source: GitSourceResource
  disconnecting: boolean
  onEdit: () => void
  onDisconnect: () => void
}) {
  const { base } = useServerBase()
  const { t } = useTranslation('gitSource')
  const additional = Object.keys(source.additional_services ?? {})
  const services = Object.keys(source.services ?? {})
  const repoWebUrl = gitRepoWebUrl(source.repo_url)
  return (
    <div className="space-y-3">
      <dl className="grid grid-cols-[max-content_1fr] gap-x-4 gap-y-1.5 text-sm">
        <dt className="text-muted-foreground">{t('connected.repository')}</dt>
        <TruncatedText
          as="dd"
          text={source.repo_url}
          className="min-w-0 truncate font-mono"
        />
        <dt className="text-muted-foreground">{t('connected.branch')}</dt>
        <dd className="font-mono">{source.branch}</dd>
        <dt className="text-muted-foreground">
          {t('connected.deployTrigger')}
        </dt>
        <dd>
          {TRIGGER_MODES.includes(source.trigger_mode)
            ? t(`triggers.${source.trigger_mode}.label`)
            : source.trigger_mode}
        </dd>
        <dt className="text-muted-foreground">{t('connected.deployToken')}</dt>
        <dd>
          {source.has_token
            ? t('connected.tokenConfigured')
            : t('connected.tokenNotSet')}
        </dd>
        {additional.length > 0 ? (
          <>
            <dt className="text-muted-foreground">
              {t('connected.alsoDeploys')}
            </dt>
            <dd className="font-mono">{additional.join(', ')}</dd>
          </>
        ) : null}
        {services.length > 0 ? (
          <>
            <dt className="text-muted-foreground">
              {t('connected.servicesFanout')}
            </dt>
            <dd className="font-mono">{services.join(', ')}</dd>
          </>
        ) : null}
      </dl>

      <GitBuildSettings appName={app.name} source={source} />

      <Suspense fallback={null}>
        <GitFetchExtrasToggle appName={app.name} source={source} />
      </Suspense>

      <GitSourceBuildArgs app={app.name} source={source} />

      <Suspense fallback={null}>
        <GitSourceReliability appName={app.name} source={source} />
      </Suspense>

      {isSshRepoUrl(source.repo_url) ? (
        <Suspense fallback={null}>
          <GitSshKeySection appName={app.name} />
        </Suspense>
      ) : null}

      <GitSourceCopyField
        id="git-source-webhook-url-connected"
        label={t('connected.webhookUrl')}
        value={serverUrl(base, source.webhook_url)}
        description={t('connected.webhookNote')}
      />

      {source.webhook_secret_grace_until ? (
        <p className="text-xs text-muted-foreground">
          {t('connected.graceUntil', {
            time: formatDateTime(new Date(source.webhook_secret_grace_until)),
          })}
        </p>
      ) : null}

      <div className="flex flex-wrap gap-2">
        {repoWebUrl ? (
          <Button
            size="sm"
            variant="outline"
            render={
              <a href={repoWebUrl} target="_blank" rel="noopener noreferrer" />
            }
            nativeButton={false}
          >
            <ExternalLinkGlassIcon className="size-5" aria-hidden="true" />
            {t('connected.openRepo')}
          </Button>
        ) : null}
        <Button type="button" size="sm" variant="outline" onClick={onEdit}>
          {t('connected.edit')}
        </Button>
        <RotateWebhookSecretDialog appName={app.name} />
        <Button
          type="button"
          size="sm"
          variant="destructive"
          disabled={disconnecting}
          onClick={onDisconnect}
        >
          {disconnecting ? <LevelrailLoader size="row" decorative /> : null}
          {t('connected.disconnect')}
        </Button>
      </div>
      <GitAccessValidate
        path={`/api/v1/apps/${encodeURIComponent(app.name)}/git-source/validate`}
      />
    </div>
  )
}
