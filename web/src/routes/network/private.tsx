import { createFileRoute } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { toast } from '@/components/ui/toast'
import { LockGlassIcon } from '@thesvg/ui-react'
import { PageBanner } from '../../components/PageBanner'
import { LazyPrivateNetworksDiagram } from '../../components/banners/LazyPass3Diagrams'
import { PrivateNetworkMap } from '../../components/network/private/PrivateNetworkMap'
import { PrivateNetworksPanel } from '../../components/network/private/PrivateNetworksPanel'
import { PrivateRulesPanel } from '../../components/network/private/PrivateRulesPanel'
import { useIsRoot } from '../../hooks/useIsRoot'
import { routeErrorMessage } from '../../lib/apiError'
import {
  useApplyPrivateNetworks,
  usePrivateNetworkMap,
  usePrivateNetworks,
} from '../../queries/privateNetworks'

export const Route = createFileRoute('/network/private')({
  component: PrivateNetworksPage,
})

function PrivateNetworksPage() {
  const { t } = useTranslation('privateNetworks')
  const isRoot = useIsRoot()
  const list = usePrivateNetworks()
  const map = usePrivateNetworkMap()
  const apply = useApplyPrivateNetworks()

  const failure = list.error ?? map.error
  if (failure) {
    return (
      <Alert variant="destructive">
        <AlertDescription>
          {t('errors.load')} {routeErrorMessage(failure)}
        </AlertDescription>
      </Alert>
    )
  }
  if (!list.data || !map.data) {
    return (
      <div className="space-y-4" aria-hidden="true">
        <Skeleton className="h-6 w-48" />
        <Skeleton className="h-64 w-full" />
      </div>
    )
  }

  const appNames = map.data.apps.map((a) => a.name)
  const remoteApps = map.data.apps.filter((a) => a.node_id).map((a) => a.name)

  const empty = list.data.networks.length === 0
  const size = empty ? 'hero' : 'compact'

  return (
    <div className="mx-auto flex w-full min-w-0 max-w-(--glinr-content-max) flex-col gap-(--glinr-page-gap)">
      <PageBanner
        icon={<LockGlassIcon size="1.4em" />}
        titleKey="privateNetworks:page.title"
        descriptionKey={
          empty
            ? 'privateNetworks:banner.description'
            : 'privateNetworks:page.description'
        }
        illustration={<LazyPrivateNetworksDiagram size={size} />}
        size={size}
        action={
          isRoot ? (
            <Button
              variant="outline"
              disabled={apply.isPending}
              onClick={() =>
                apply.mutate(undefined, {
                  onSuccess: (r) =>
                    toast.add({
                      title: r.enforced
                        ? t('page.applied')
                        : t('page.notApplied'),
                      type: r.enforced ? 'success' : 'error',
                    }),
                  onError: (err) =>
                    toast.add({ title: err.message, type: 'error' }),
                })
              }
            >
              {t('page.apply')}
            </Button>
          ) : null
        }
      />
      <PrivateNetworkMap data={map.data} />
      <PrivateNetworksPanel
        networks={list.data.networks}
        apps={appNames}
        remoteApps={remoteApps}
      />
      <PrivateRulesPanel
        rules={list.data.rules}
        apps={appNames}
        remoteApps={remoteApps}
      />
    </div>
  )
}
