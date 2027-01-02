import { createFileRoute } from '@tanstack/react-router'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { ReposTab } from '../../components/proxy/repos/ReposTab'

// Proxy configuration kept in Git. Check only: nothing here changes live traffic.
export const Route = createFileRoute('/network/proxy-repos')({
  component: ProxyReposPage,
})

function ProxyReposPage() {
  const t = useUntypedNamespaceT('proxyRepos')
  return (
    <div className="mx-auto flex w-full min-w-0 max-w-(--glinr-content-max) flex-col gap-(--glinr-page-gap)">
      <h1 className="text-xl font-semibold">{t('title')}</h1>
      <ReposTab />
    </div>
  )
}

// ref: d36d34190e54
