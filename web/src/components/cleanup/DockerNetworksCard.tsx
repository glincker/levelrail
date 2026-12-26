import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Banner } from '@/components/ui/banner'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Skeleton } from '@/components/ui/skeleton'
import { toast } from '@/components/ui/toast'
import { useIsRoot } from '../../hooks/useIsRoot'
import { ApiError } from '../../lib/apiError'
import { scrollIfHashed } from '../../lib/paletteFields'
import {
  usePruneNetworks,
  useSystemNetworks,
} from '../../queries/systemNetworks'

export function DockerNetworksCard() {
  const { t } = useTranslation('janitor')
  const isRoot = useIsRoot()
  const networks = useSystemNetworks()
  const preview = usePruneNetworks()
  const prune = usePruneNetworks()
  const [confirming, setConfirming] = useState(false)

  if (networks.error instanceof ApiError && networks.error.status === 403) {
    return null
  }
  const data = networks.data
  const list = data?.networks ?? []
  const candidates = preview.data?.candidates ?? []

  return (
    <Card id="docker-networks" ref={scrollIfHashed}>
      <CardHeader>
        <CardTitle>{t('networks.title')}</CardTitle>
        <CardDescription>{t('networks.description')}</CardDescription>
      </CardHeader>
      <CardContent className="space-y-3">
        {networks.isPending ? <Skeleton className="h-24 w-full" /> : null}
        {networks.error ? (
          <Banner
            variant="critical"
            title={t('networks.loadError')}
            action={
              <Button
                size="sm"
                variant="outline"
                loading={networks.isFetching}
                onClick={() => void networks.refetch()}
              >
                {t('retry', { ns: 'cleanup' })}
              </Button>
            }
          >
            {networks.error.message}
          </Banner>
        ) : null}
        {data ? (
          <>
            <p className="text-sm text-muted-foreground">
              {data.pool.enabled
                ? t('networks.pool', {
                    used: data.pool.in_use,
                    capacity: data.pool.capacity,
                    percent: data.pool.percent,
                    cidr: data.pool.cidr,
                  })
                : t('networks.poolOff')}
            </p>
            {list.length === 0 ? (
              <p className="text-sm text-muted-foreground">
                {t('networks.empty')}
              </p>
            ) : (
              <ul className="max-h-80 divide-y divide-border overflow-y-auto">
                {list.map((n) => (
                  <li
                    key={n.name}
                    className="flex flex-wrap items-center gap-2 py-2 text-sm"
                  >
                    <span className="min-w-0 font-medium break-all">
                      {n.name}
                    </span>
                    <span className="text-muted-foreground">
                      {[n.owner_kind, n.owner_name].filter(Boolean).join(' ')}
                    </span>
                    <span className="ml-auto text-muted-foreground">
                      {t('networks.attached', { count: n.attached_containers })}
                    </span>
                    {n.foreign_instance ? (
                      <Badge variant="muted">{t('networks.foreign')}</Badge>
                    ) : n.removable ? (
                      <Badge variant="warning">{t('networks.unused')}</Badge>
                    ) : null}
                  </li>
                ))}
              </ul>
            )}
            {isRoot ? (
              <Button
                size="sm"
                variant="outline"
                loading={preview.isPending}
                onClick={() => {
                  prune.reset()
                  preview.mutate(true, {
                    onSuccess: (r) => {
                      if ((r.candidates ?? []).length > 0) setConfirming(true)
                      else toast.add({ title: t('networks.nothing') })
                    },
                    onError: (e) =>
                      toast.add({ title: e.message, type: 'error' }),
                  })
                }}
              >
                {t('networks.removeUnused')}
              </Button>
            ) : null}
          </>
        ) : null}
      </CardContent>
      <ConfirmDialog
        open={confirming}
        onOpenChange={setConfirming}
        title={t('networks.confirmTitle')}
        description={t('networks.confirmBody')}
        consequences={candidates}
        confirmLabel={t('networks.removeUnused')}
        tone="destructive"
        pending={prune.isPending}
        error={prune.error?.message}
        onConfirm={() => {
          prune.mutate(false, {
            onSuccess: (r) => {
              setConfirming(false)
              toast.add({
                title: t('networks.removed', {
                  count: (r.removed ?? []).length,
                }),
                type: 'success',
              })
            },
          })
        }}
      />
    </Card>
  )
}

// ref: 061d3c2b06f0
