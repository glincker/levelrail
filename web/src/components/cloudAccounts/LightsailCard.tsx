import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { CopyButton } from '@/components/ui/copy-button'
import { messageOf } from '../../lib/cloudAwsServices'
import { lightsailCanChange } from '../../lib/cloudLightsail'
import {
  useAwsLightsailAction,
  useAwsLightsailInstances,
  useAwsLightsailStaticIps,
} from '../../queries/cloudLightsail'
import { StateLine } from './AwsServiceShared'

function StaticIps({ id }: Readonly<{ id: string }>) {
  const { t } = useTranslation('cloudAccounts')
  const list = useAwsLightsailStaticIps(id)
  return (
    <div className="space-y-1">
      <h4 className="text-xs font-medium">
        {t('services.lightsail.staticIps')}
      </h4>
      <StateLine
        pending={list.isPending}
        error={list.error}
        onRetry={() => {
          void list.refetch()
        }}
        empty={
          list.data?.length === 0
            ? t('services.lightsail.noStaticIps')
            : undefined
        }
      />
      <ul className="space-y-1">
        {(list.data ?? []).map((ip) => (
          <li
            key={ip.name}
            className="flex flex-wrap items-center gap-2 text-sm"
          >
            <span className="font-mono text-xs">{ip.ip}</span>
            <CopyButton value={ip.ip} />
            <span className="text-xs text-muted-foreground">{ip.name}</span>
            {ip.attached ? (
              <span className="text-xs text-muted-foreground">
                {t('services.lightsail.heldBy', { name: ip.attached_to })}
              </span>
            ) : (
              <Badge variant="outline">
                {t('services.lightsail.unattached')}
              </Badge>
            )}
          </li>
        ))}
      </ul>
    </div>
  )
}

export function LightsailCard({
  id,
  canDelete,
}: Readonly<{ id: string; canDelete: boolean }>) {
  const { t } = useTranslation('cloudAccounts')
  const list = useAwsLightsailInstances(id)
  const act = useAwsLightsailAction(id)
  const [deleting, setDeleting] = useState<string | null>(null)
  const [asking, setAsking] = useState<{
    kind: 'stop' | 'reboot'
    name: string
  } | null>(null)
  const ask = (kind: 'stop' | 'reboot', name: string) => {
    act.reset()
    setAsking({ kind, name })
  }
  const empty =
    list.data?.length === 0 ? t('services.lightsail.empty') : undefined
  return (
    <div className="space-y-2">
      {act.isError ? (
        <p role="alert" className="text-sm text-destructive">
          {messageOf(act.error)}
        </p>
      ) : null}
      <StateLine
        pending={list.isPending}
        error={list.error}
        empty={empty}
        onRetry={() => {
          void list.refetch()
        }}
      />
      <ul className="space-y-1">
        {(list.data ?? []).map((i) => (
          <li
            key={i.name}
            className="flex flex-wrap items-center gap-2 text-sm"
          >
            <span className="font-mono text-xs">{i.name}</span>
            <span className="text-xs text-muted-foreground">
              {i.state} · {i.bundle_id}
              {i.public_ip ? ` · ${i.public_ip}` : ''}
            </span>
            {i.public_ip ? <CopyButton value={i.public_ip} /> : null}
            {lightsailCanChange(i) ? (
              <span className="ml-auto flex gap-1">
                <Button
                  size="sm"
                  variant="outline"
                  disabled={act.isPending}
                  onClick={() => {
                    if (i.state === 'running') ask('stop', i.name)
                    else act.mutate({ kind: 'start', name: i.name })
                  }}
                >
                  {i.state === 'running'
                    ? t('services.lightsail.stop')
                    : t('services.lightsail.start')}
                </Button>
                {i.state === 'running' ? (
                  <Button
                    size="sm"
                    variant="outline"
                    disabled={act.isPending}
                    onClick={() => {
                      ask('reboot', i.name)
                    }}
                  >
                    {t('services.lightsail.reboot')}
                  </Button>
                ) : null}
                <Button
                  size="sm"
                  variant="outline"
                  disabled={act.isPending}
                  onClick={() => {
                    act.mutate({ kind: 'snapshot', name: i.name })
                  }}
                >
                  {t('services.lightsail.snapshot')}
                </Button>
                {canDelete ? (
                  <Button
                    size="sm"
                    variant="outline"
                    onClick={() => {
                      setDeleting(i.name)
                    }}
                  >
                    {t('services.lightsail.delete')}
                  </Button>
                ) : null}
              </span>
            ) : null}
          </li>
        ))}
      </ul>
      <StaticIps id={id} />
      {asking === null ? null : (
        <ConfirmDialog
          open
          onOpenChange={(open) => {
            if (!open) setAsking(null)
          }}
          title={t(`services.lightsail.${asking.kind}Title`, {
            name: asking.name,
          })}
          description={t(`services.lightsail.${asking.kind}Body`)}
          confirmLabel={t(`services.lightsail.${asking.kind}`)}
          tone="destructive"
          pending={act.isPending}
          error={act.isError ? messageOf(act.error) : null}
          onConfirm={() => {
            act.mutate(asking, {
              onSuccess: () => {
                setAsking(null)
              },
            })
          }}
        />
      )}
      {deleting === null ? null : (
        <ConfirmDialog
          open
          onOpenChange={(open) => {
            if (!open) setDeleting(null)
          }}
          title={t('services.lightsail.deleteTitle')}
          description={t('services.lightsail.deleteBody')}
          confirmLabel={t('services.lightsail.delete')}
          requireTyped={deleting}
          pending={act.isPending}
          error={act.isError ? messageOf(act.error) : null}
          onConfirm={() => {
            act.mutate(
              { kind: 'delete', name: deleting },
              {
                onSuccess: () => {
                  setDeleting(null)
                },
              },
            )
          }}
        />
      )}
    </div>
  )
}
