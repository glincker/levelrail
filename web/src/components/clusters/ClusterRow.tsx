import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  ChevronRightGlassIcon,
  PlugZapGlassIcon,
  TrashGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import { BrandIcon } from '@/components/BrandIcon'
import { cn } from '@/lib/utils'
import { formatRelativeTime } from '../../lib/relativeTime'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { RoleGate } from '@/components/ui/RoleGate'
import { toast } from '@/components/ui/toast'
import { useDisconnectCluster, useTestCluster } from '../../queries/clusters'
import type { Cluster } from '../../types/clusters'
import { ClusterDetail } from './ClusterDetail'
import { ClipReveal } from '@/components/ui/ClipReveal'

const KNOWN_CLASSES = [
  'ok',
  'unauthorized',
  'forbidden',
  'error',
  'unreachable',
] as const
type KnownClass = (typeof KNOWN_CLASSES)[number]

function knownClass(c: string): KnownClass | null {
  return KNOWN_CLASSES.find((k) => k === c) ?? null
}

const RING: Record<'ok' | 'bad' | 'none', string> = {
  ok: 'ring-tone-success-border bg-tone-success-soft',
  bad: 'ring-tone-danger-border bg-tone-danger-soft',
  none: 'ring-border bg-muted',
}

export function ClusterRow({ cluster }: Readonly<{ cluster: Cluster }>) {
  const { t } = useTranslation('clusters')
  const [open, setOpen] = useState(false)
  const [confirming, setConfirming] = useState(false)
  const test = useTestCluster()
  const disconnect = useDisconnectCluster()

  const checkClass = test.data?.class ?? cluster.last_check_class ?? ''
  const known = knownClass(checkClass)
  const statusKey = known ?? 'untested'

  return (
    <li className="rounded-(--glinr-radius-card) bg-card shadow-(--glinr-elev-1)">
      <div className="flex flex-wrap items-center gap-x-3 gap-y-2 px-3 py-2.5 text-sm">
        <button
          type="button"
          aria-expanded={open}
          aria-label={t('list.toggle', { name: cluster.name })}
          onClick={() => {
            setOpen((v) => !v)
          }}
          className="flex min-w-0 flex-1 basis-56 items-center gap-2 rounded text-left focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
        >
          <span
            role="img"
            aria-label={t('list.healthLabel', {
              name: cluster.name,
              status: t(`status.${statusKey}`),
            })}
            className={cn(
              'grid size-9 shrink-0 place-items-center rounded-full ring-2 ring-inset',
              RING[checkClass === 'ok' ? 'ok' : known ? 'bad' : 'none'],
            )}
          >
            <BrandIcon name="kubernetes" className="size-5" />
          </span>
          <span className="min-w-0">
            <span className="block truncate font-medium">
              <ClipReveal text={cluster.name} />
              {cluster.name}
            </span>
            <span className="block truncate text-xs text-muted-foreground">
              <ClipReveal text={cluster.server} />
              {cluster.server}
            </span>
          </span>
          <ChevronRightGlassIcon
            aria-hidden="true"
            className={cn(
              'size-4 shrink-0 text-muted-foreground transition-transform motion-reduce:transition-none',
              open && 'rotate-90',
            )}
          />
        </button>
        <Badge variant="muted">{t(`auth.${cluster.auth_mode}`)}</Badge>
        <Badge variant={cluster.kind === 'local' ? 'warning' : 'muted'}>
          {t(`kind.${cluster.kind}`)}
        </Badge>
        <Badge
          variant={
            checkClass === 'ok' ? 'success' : known ? 'destructive' : 'muted'
          }
        >
          {t(`status.${statusKey}`)}
        </Badge>
        <span className="text-xs text-muted-foreground">
          {cluster.last_checked_at
            ? t('list.checked', {
                when: formatRelativeTime(cluster.last_checked_at),
              })
            : t('list.neverChecked')}
        </span>
        <div className="ml-auto flex items-center gap-2">
          <Button
            size="sm"
            variant="outline"
            aria-label={t('detail.openNamed', { name: cluster.name })}
            render={
              <Link to="/clusters/$name" params={{ name: cluster.name }} />
            }
          >
            {t('detail.open')}
          </Button>
          <Button
            type="button"
            size="sm"
            variant="outline"
            disabled={test.isPending}
            onClick={() => {
              test.mutate(cluster.name, {
                onError: (e) => {
                  toast.add({ title: e.message, type: 'error' })
                },
              })
            }}
          >
            <PlugZapGlassIcon aria-hidden="true" />
            {test.isPending ? t('actions.testing') : t('actions.test')}
          </Button>
          <RoleGate ability="root">
            <Button
              type="button"
              size="sm"
              variant="outline"
              aria-label={t('actions.disconnectNamed', { name: cluster.name })}
              onClick={() => {
                setConfirming(true)
              }}
            >
              <TrashGlassIcon aria-hidden="true" />
              {t('actions.disconnect')}
            </Button>
          </RoleGate>
        </div>
        {test.data?.cluster_admin ? (
          <p
            role="status"
            className="flex w-full items-center gap-1.5 text-xs text-tone-warning"
          >
            <TriangleAlertGlassIcon aria-hidden="true" className="size-4" />
            {t('adminWarning')}
          </p>
        ) : null}
      </div>
      {open ? <ClusterDetail name={cluster.name} kind={cluster.kind} /> : null}
      <ConfirmDialog
        open={confirming}
        onOpenChange={setConfirming}
        tone="destructive"
        title={t('disconnect.title', { name: cluster.name })}
        description={t('disconnect.description')}
        requireTyped={cluster.name}
        confirmLabel={t('disconnect.confirm')}
        pendingLabel={t('disconnect.pending')}
        pending={disconnect.isPending}
        error={disconnect.error?.message ?? null}
        focusCancel
        onConfirm={() => {
          disconnect.mutate(cluster.name, {
            onSuccess: () => {
              setConfirming(false)
              toast.add({ title: t('disconnect.done'), type: 'success' })
            },
          })
        }}
      />
    </li>
  )
}
