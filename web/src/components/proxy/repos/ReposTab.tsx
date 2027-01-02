import { lazy, Suspense, useState } from 'react'
import { GitBranchGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { EmptyState } from '@/components/ui/empty-state'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { useProxyRepos } from '../../../queries/proxyRepos'
import { LoadError } from '../../LoadError'
import { RepoCard } from './RepoCard'

const ConnectRepoDialog = lazy(() => import('./ConnectRepoDialog'))

export function ReposTab() {
  const t = useUntypedNamespaceT('proxyRepos')
  const { data, error, refetch } = useProxyRepos()
  const [connecting, setConnecting] = useState(false)

  return (
    <section className="space-y-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <p className="text-sm text-muted-foreground">{t('intro')}</p>
        <Button
          type="button"
          writeAction
          onClick={() => {
            setConnecting(true)
          }}
        >
          {t('connect')}
        </Button>
      </div>
      {error ? (
        <LoadError error={error} onRetry={() => void refetch()} />
      ) : null}
      {!data && !error ? <p className="text-sm">{t('loading')}</p> : null}
      {data?.length === 0 ? (
        <EmptyState
          kind="first-run"
          icon={<GitBranchGlassIcon className="size-5" />}
          title={t('empty')}
          description={t('emptyHint')}
        />
      ) : null}
      {data && data.length > 0 ? (
        <ul className="space-y-3">
          {data.map((repo) => (
            <RepoCard key={repo.id} repo={repo} />
          ))}
        </ul>
      ) : null}
      {connecting ? (
        <Suspense fallback={null}>
          <ConnectRepoDialog
            takenNames={(data ?? []).map((r) => r.name)}
            onClose={() => {
              setConnecting(false)
            }}
          />
        </Suspense>
      ) : null}
    </section>
  )
}

// ref: a08d1245f60e
