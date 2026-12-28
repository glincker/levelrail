import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Input } from '@/components/ui/input'
import { useAbilities } from '../../hooks/useAbilities'
import {
  useConnectTrueNas,
  useCreateTrueNasShare,
  useDisconnectTrueNas,
  useTrueNasOverview,
  useTrueNasStatus,
  type TrueNasConnect,
  type TrueNasShare,
} from '../../queries/truenas'
import { BrandIcon } from '../BrandIcon'

const FIELDS = [
  { id: 'host', label: 'host', type: 'text' },
  { id: 'api_key', label: 'apiKey', type: 'password' },
  { id: 'fingerprint', label: 'fingerprint', type: 'text' },
] as const

const PROTOCOLS = ['nfs', 'smb'] as const

const EMPTY: TrueNasConnect = { host: '', api_key: '', fingerprint: '' }

/** TrueNAS pools, disks and alerts, with a new dataset and share. */
export function TrueNasCard() {
  const { t } = useTranslation('truenas')
  const { can } = useAbilities()
  const status = useTrueNasStatus(can('root'))
  const connected = status.data?.connected === true
  const overview = useTrueNasOverview(connected)
  const connect = useConnectTrueNas()
  const disconnect = useDisconnectTrueNas()
  const create = useCreateTrueNasShare()
  const [open, setOpen] = useState(false)
  const [forget, setForget] = useState(false)
  const [form, setForm] = useState(EMPTY)
  const [share, setShare] = useState<TrueNasShare>({
    dataset: '',
    protocol: 'nfs',
  })
  const [asking, setAsking] = useState(false)
  if (!status.data) return null
  const data = overview.data

  return (
    <section
      aria-label={t('title')}
      className="glinr-surface space-y-2 p-(--glinr-card-pad)"
    >
      <header className="flex flex-wrap items-center gap-2">
        <BrandIcon name="truenas" className="size-5" />
        <h2 className="text-sm font-semibold">{t('title')}</h2>
        {status.data.host ? (
          <span className="text-xs break-all text-muted-foreground">
            {status.data.host}
          </span>
        ) : null}
        <Button
          type="button"
          size="sm"
          variant="outline"
          writeAction
          className="ml-auto"
          onClick={() => (connected ? setForget(true) : setOpen(!open))}
        >
          {connected ? t('disconnect') : t('connect')}
        </Button>
      </header>
      {!connected && open ? (
        <form
          className="grid gap-2 sm:grid-cols-3"
          onSubmit={(e) => {
            e.preventDefault()
            connect.mutate(form, { onSuccess: () => setForm(EMPTY) })
          }}
        >
          {FIELDS.map((f) => (
            <label key={f.id} className="space-y-1 text-xs">
              <span>{t(f.label)}</span>
              <Input
                type={f.type}
                autoComplete="off"
                required={f.id !== 'fingerprint'}
                value={form[f.id]}
                onChange={(e) => setForm({ ...form, [f.id]: e.target.value })}
              />
            </label>
          ))}
          <p className="text-xs text-muted-foreground sm:col-span-3">
            {t('fingerprintHint')}
          </p>
          {connect.error ? (
            <p
              role="alert"
              className="text-xs break-all text-tone-danger sm:col-span-3"
            >
              {connect.error.message}
            </p>
          ) : null}
          <Button type="submit" size="sm" disabled={connect.isPending}>
            {t('connect')}
          </Button>
        </form>
      ) : null}
      {connected && overview.error ? (
        <p role="alert" className="text-xs text-tone-danger">
          {overview.error.message}
        </p>
      ) : null}
      {connected && data ? (
        <>
          <ul className="flex flex-wrap gap-x-4 gap-y-1 text-sm">
            {data.pools.map((p) => (
              <li key={p.name} className="flex items-center gap-2">
                {t('pool', {
                  name: p.name,
                  used: p.size ? Math.round((p.allocated / p.size) * 100) : 0,
                })}
                <Badge variant={p.healthy ? 'success' : 'destructive'}>
                  {p.healthy ? t('healthy') : t('degraded')}
                </Badge>
              </li>
            ))}
            <li className="text-muted-foreground">
              {t('disks', { count: data.disks.length })}
            </li>
          </ul>
          {data.alerts.length === 0 ? (
            <p className="text-xs text-muted-foreground">{t('noAlerts')}</p>
          ) : (
            <ul className="max-h-40 overflow-y-auto text-xs">
              {data.alerts.map((a) => (
                <li key={a.formatted} className="break-words">
                  {a.level}: {a.formatted}
                </li>
              ))}
            </ul>
          )}
          <form
            className="flex flex-wrap items-end gap-2"
            onSubmit={(e) => {
              e.preventDefault()
              create.reset()
              setAsking(true)
            }}
          >
            <label className="space-y-1 text-xs">
              <span>{t('dataset')}</span>
              <Input
                required
                value={share.dataset}
                onChange={(e) =>
                  setShare({ ...share, dataset: e.target.value })
                }
              />
            </label>
            <fieldset className="flex items-center gap-2 text-xs">
              <legend className="sr-only">{t('protocol')}</legend>
              {PROTOCOLS.map((p) => (
                <label key={p} className="flex items-center gap-1">
                  <input
                    type="radio"
                    name="truenas-protocol"
                    checked={share.protocol === p}
                    onChange={() => setShare({ ...share, protocol: p })}
                  />
                  {p.toUpperCase()}
                </label>
              ))}
            </fieldset>
            <Button type="submit" size="sm" variant="outline" writeAction>
              {t('share')}
            </Button>
          </form>
          {create.data ? (
            <p role="status" className="text-xs text-tone-success">
              {t('shared', { path: create.data.path })}{' '}
              <Link
                to="/settings/network-shares"
                className="underline underline-offset-4"
              >
                {t('useShare')}
              </Link>
            </p>
          ) : null}
        </>
      ) : null}
      <ConfirmDialog
        open={asking}
        onOpenChange={setAsking}
        title={t('share')}
        description={t('shareConfirm', {
          dataset: share.dataset,
          protocol: share.protocol.toUpperCase(),
        })}
        confirmLabel={t('share')}
        pending={create.isPending}
        error={create.error?.message ?? null}
        onConfirm={() =>
          create.mutate(share, { onSuccess: () => setAsking(false) })
        }
      />
      <ConfirmDialog
        open={forget}
        onOpenChange={setForget}
        title={t('disconnect')}
        description={t('disconnectConfirm')}
        confirmLabel={t('disconnect')}
        pending={disconnect.isPending}
        error={disconnect.error?.message ?? null}
        onConfirm={() =>
          disconnect.mutate(undefined, { onSuccess: () => setForget(false) })
        }
      />
    </section>
  )
}

// ref: 44d0318c1792
