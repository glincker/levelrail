import { LoadError } from '@/components/LoadError'
import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  PlugGlassIcon,
  ShieldAlertGlassIcon,
  ShieldCheckGlassIcon,
} from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button, buttonVariants } from '@/components/ui/button'
import { EmptyState } from '@/components/ui/empty-state'
import { Input } from '@/components/ui/input'
import { StatusBadge } from '@/components/ui/status-badge'
import { BrandTile } from '@/components/BrandLogoBadge'
import { PageTemplate } from '@/components/shell/PageTemplate'
import { gitProvidersQueryOptions } from '@/queries/gitProviders'
import type { GitProviderStatus, GitProviderName } from '@/types/gitProviders'
import type { Tone } from '@/components/kit/tone'
import { matches, useHashTarget } from './HubsPagesFind'

export { VariablesHub } from './HubsPagesVariables'

const LINK = buttonVariants({ variant: 'outline', size: 'sm' })
const ROW =
  'flex flex-wrap items-center justify-between gap-3 rounded-md border px-3 py-2 outline-none'

type ProviderTo =
  | '/settings/github-app'
  | '/settings/gitlab-app'
  | '/settings/bitbucket-app'
  | '/settings/bitbucket-server-app'
  | '/settings/gitea-app'
  | '/settings/forgejo-app'
  | '/settings/azure-devops-app'

const PROVIDER_TO: Record<GitProviderName, ProviderTo> = {
  github: '/settings/github-app',
  gitlab: '/settings/gitlab-app',
  bitbucket: '/settings/bitbucket-app',
  bitbucket_server: '/settings/bitbucket-server-app',
  gitea: '/settings/gitea-app',
  forgejo: '/settings/forgejo-app',
  azure_devops: '/settings/azure-devops-app',
}

function healthTone(status: string | undefined): Tone {
  if (status === 'revoked') return 'danger'
  if (status === 'needs_reauthorize' || status === 'rate_limited')
    return 'warning'
  return 'success'
}

// Brand marks come from the thesvg library through BrandTile, never vendored.
const GIT_PROVIDER_BRAND: Record<GitProviderName, string> = {
  github: 'github',
  gitlab: 'gitlab',
  bitbucket: 'bitbucket',
  bitbucket_server: 'bitbucket',
  gitea: 'gitea',
  forgejo: 'forgejo',
  azure_devops: 'azure',
}

function toneOf(p: GitProviderStatus): Tone {
  return p.connected ? healthTone(p.connection?.status) : 'neutral'
}

const RANK: Record<string, number> = { danger: 0, warning: 1, success: 2 }

function needsFix(p: GitProviderStatus): boolean {
  const tone = toneOf(p)
  return tone === 'danger' || tone === 'warning'
}

export function SourcesHub() {
  const { t } = useTranslation('hubs', { keyPrefix: 'sources' })
  const { t: f } = useTranslation('hubsFind', { keyPrefix: 'sources' })
  const providers = useQuery(gitProvidersQueryOptions())
  const [query, setQuery] = useState('')
  const [attentionOnly, setAttentionOnly] = useState(false)
  const all = providers.data ?? []
  const attention = all.filter(needsFix).length
  const shown = all
    .filter(
      (p) =>
        (!attentionOnly || needsFix(p)) &&
        matches(query, t(`provider.${p.provider}`), p.provider),
    )
    .sort((a, b) => (RANK[toneOf(a)] ?? 3) - (RANK[toneOf(b)] ?? 3))
  return (
    <PageTemplate title={t('page.title')} description={t('page.description')}>
      {providers.isPending ? (
        <p className="text-sm text-muted-foreground">{t('loading')}</p>
      ) : providers.isError ? (
        <LoadError
          title={t('error')}
          error={providers.error}
          onRetry={() => void providers.refetch()}
        />
      ) : all.length === 0 ? (
        <EmptyState
          icon={<PlugGlassIcon className="size-6" />}
          title={t('empty.title')}
          description={t('empty.description')}
        />
      ) : (
        <div className="space-y-3">
          <div role="search" className="flex flex-wrap items-center gap-2">
            <Input
              type="search"
              className="min-w-0 flex-1 sm:max-w-xs"
              aria-label={f('search')}
              placeholder={f('search')}
              value={query}
              onChange={(e) => {
                setQuery(e.target.value)
              }}
            />
            <Button
              variant={attentionOnly ? 'default' : 'outline'}
              size="sm"
              aria-pressed={attentionOnly}
              onClick={() => {
                setAttentionOnly((v) => !v)
              }}
            >
              {f('attentionOnly')}
            </Button>
            <span role="status">
              {attention > 0 ? (
                <Badge variant="warning">
                  {f('attention', { count: attention })}
                </Badge>
              ) : null}
            </span>
          </div>
          {shown.length === 0 ? (
            <p className="text-sm text-muted-foreground">{f('noMatch')}</p>
          ) : (
            <ul className="space-y-2">
              {shown.map((p) => (
                <SourceRow key={p.provider} provider={p} />
              ))}
            </ul>
          )}
        </div>
      )}
    </PageTemplate>
  )
}

function SourceRow({ provider: p }: { provider: GitProviderStatus }) {
  const { t } = useTranslation('hubs', { keyPrefix: 'sources' })
  const { t: f } = useTranslation('hubsFind', { keyPrefix: 'sources' })
  const id = `source-${p.provider}`
  const { attach, active } = useHashTarget(id)
  const tone = toneOf(p)
  const status = p.connection?.status
  const name = t(`provider.${p.provider}`)
  const label = !p.connected
    ? t('status.notConnected')
    : t(`status.${status ?? 'ok'}`)
  const reconnect = status === 'revoked' || status === 'needs_reauthorize'
  const action = !p.connected
    ? f('connect')
    : reconnect
      ? f('reconnect')
      : t('manage')
  return (
    <li
      id={id}
      ref={attach}
      tabIndex={-1}
      aria-current={active ? 'location' : undefined}
      className={`${ROW} ${
        tone === 'danger'
          ? 'border-tone-danger-border'
          : tone === 'warning'
            ? 'border-tone-warning-border'
            : 'border-border'
      } ${active ? 'ring-2 ring-ring' : ''}`}
    >
      <a
        href={`#${id}`}
        className="flex items-center gap-2.5 text-sm font-medium focus-visible:outline-2 focus-visible:outline-ring"
      >
        <BrandTile
          name={GIT_PROVIDER_BRAND[p.provider]}
          label={name}
          size="sm"
        />
        {name}
      </a>
      <span className="flex flex-wrap items-center gap-3">
        <StatusBadge
          tone={tone}
          label={label}
          icon={
            tone === 'success'
              ? ShieldCheckGlassIcon
              : tone === 'neutral'
                ? PlugGlassIcon
                : ShieldAlertGlassIcon
          }
        />
        <span className="text-sm text-muted-foreground">
          {t('accounts', { count: p.connections ?? 0 })}
        </span>
        <Link
          to={PROVIDER_TO[p.provider]}
          aria-label={`${action}: ${name}`}
          className={reconnect ? buttonVariants({ size: 'sm' }) : LINK}
        >
          {action}
        </Link>
      </span>
    </li>
  )
}
