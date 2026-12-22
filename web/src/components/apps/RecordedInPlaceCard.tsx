import { useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card } from '@/components/ui/card'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import {
  adoptDiscoveryKey,
  useAdoptDiscovery,
  type AdoptContainer,
} from '../../queries/adoptDiscovery'
import { useAppListOptional } from '../../queries/apps'
import { useStopOrphanedContainer } from '../../queries/containers'

function Row({ container }: { container: AdoptContainer }) {
  const { t } = useTranslation('migrate')
  const [confirming, setConfirming] = useState(false)
  const stop = useStopOrphanedContainer()
  const queryClient = useQueryClient()
  const apps = useAppListOptional()
  const copy = apps.data?.find((a) => a.image === container.image)
  const name = container.name.replace(/^\//, '')
  return (
    <li className="space-y-1">
      <div className="flex flex-wrap items-center gap-2">
        <span className="font-medium break-all">{name}</span>
        <Badge variant={container.state === 'running' ? 'success' : 'warning'}>
          {container.state}
        </Badge>
        <span className="text-muted-foreground break-all">
          {container.image}
        </span>
        {container.state === 'running' && (
          <Button
            size="sm"
            variant="outline"
            className="ms-auto"
            onClick={() => {
              setConfirming(true)
            }}
          >
            {t('inPlace.stop')}
          </Button>
        )}
      </div>
      {copy && (
        <p className="text-muted-foreground">
          <Link
            to="/apps/$name"
            params={{ name: copy.name }}
            className="underline"
          >
            {t('inPlace.duplicate', { name: copy.name })}
          </Link>
        </p>
      )}
      <ConfirmDialog
        open={confirming}
        onOpenChange={setConfirming}
        title={t('inPlace.stopTitle', { name })}
        description={t('inPlace.stopBody')}
        confirmLabel={t('inPlace.stop')}
        onConfirm={() => {
          stop.mutate(name, {
            onSuccess: () => {
              setConfirming(false)
              void queryClient.invalidateQueries({
                queryKey: adoptDiscoveryKey,
              })
            },
          })
        }}
      />
    </li>
  )
}

/** Stacks recorded as left where they are. Renders nothing without any, or without access. */
export function RecordedInPlaceCard() {
  const { t } = useTranslation('migrate')
  const discovery = useAdoptDiscovery()
  const recorded = discovery.data?.candidates?.filter((c) => c.adopted) ?? []
  if (recorded.length === 0) return null
  return (
    <Card className="space-y-3 p-4 text-sm">
      <div>
        <h2 className="text-base font-semibold">{t('inPlace.title')}</h2>
        <p className="text-muted-foreground">{t('inPlace.hint')}</p>
      </div>
      {recorded.map((c) => (
        <section key={c.id} className="space-y-2">
          <h3 className="font-semibold break-all">{c.name}</h3>
          <ul className="space-y-2">
            {c.containers.map((ct) => (
              <Row key={ct.id} container={ct} />
            ))}
          </ul>
        </section>
      ))}
    </Card>
  )
}
