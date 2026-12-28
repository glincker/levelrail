import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Input } from '@/components/ui/input'
import { useAbilities } from '../../hooks/useAbilities'
import {
  useConnectProxmox,
  useDisconnectProxmox,
  useProxmoxInventory,
  useProxmoxStatus,
  type ProxmoxConnect,
} from '../../queries/proxmox'
import { BrandIcon } from '../BrandIcon'
import { ProxmoxBackups } from './ProxmoxBackups'

const FIELDS = [
  { id: 'url', label: 'url', type: 'url', placeholder: 'https://pve.lan:8006' },
  {
    id: 'token_id',
    label: 'tokenId',
    type: 'text',
    placeholder: 'root@pam!name',
  },
  { id: 'secret', label: 'secret', type: 'password', placeholder: '' },
  { id: 'fingerprint', label: 'fingerprint', type: 'text', placeholder: '' },
] as const

const EMPTY: ProxmoxConnect = {
  url: '',
  token_id: '',
  secret: '',
  fingerprint: '',
}

/** Proxmox connection and its VM and container inventory. */
export function ProxmoxCard() {
  const { t } = useTranslation('proxmox')
  const { can } = useAbilities()
  const status = useProxmoxStatus(can('root'))
  const connected = status.data?.connected === true
  const inventory = useProxmoxInventory(connected)
  const connect = useConnectProxmox()
  const disconnect = useDisconnectProxmox()
  const [open, setOpen] = useState(false)
  const [confirm, setConfirm] = useState(false)
  const [form, setForm] = useState(EMPTY)
  if (!status.data) return null
  const inv = inventory.data

  return (
    <section
      aria-label={t('title')}
      className="glinr-surface space-y-2 p-(--glinr-card-pad)"
    >
      <header className="flex flex-wrap items-center gap-2">
        <BrandIcon name="proxmox" className="size-5" />
        <h2 className="text-sm font-semibold">{t('title')}</h2>
        {inv ? (
          <span className="text-xs text-muted-foreground">
            {t('guests', { count: inv.guests.length })}
          </span>
        ) : null}
        <Button
          type="button"
          size="sm"
          variant="outline"
          writeAction
          className="ml-auto"
          onClick={() => (connected ? setConfirm(true) : setOpen(!open))}
        >
          {connected ? t('disconnect') : t('connect')}
        </Button>
      </header>
      {!connected && open ? (
        <form
          className="grid gap-2 sm:grid-cols-2"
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
                placeholder={f.placeholder}
                required={f.id !== 'fingerprint'}
                value={form[f.id]}
                onChange={(e) => setForm({ ...form, [f.id]: e.target.value })}
              />
            </label>
          ))}
          <p className="text-xs text-muted-foreground sm:col-span-2">
            {t('fingerprintHint')}
          </p>
          {connect.error ? (
            <p
              role="alert"
              className="text-xs break-all text-tone-danger sm:col-span-2"
            >
              {connect.error.message}
            </p>
          ) : null}
          <Button type="submit" size="sm" disabled={connect.isPending}>
            {t('connect')}
          </Button>
        </form>
      ) : null}
      {connected && inventory.error ? (
        <p role="alert" className="text-xs text-tone-danger">
          {inventory.error.message}
        </p>
      ) : null}
      {connected && inv ? (
        <>
          <ul className="flex flex-wrap gap-x-4 gap-y-1 text-xs text-muted-foreground">
            {inv.nodes.map((n) => (
              <li key={n.node}>
                {t('node', { name: n.node, status: n.status })}
              </li>
            ))}
            {inv.storage.map((s) => (
              <li key={`${s.node}/${s.storage}`}>
                {t('storage', {
                  name: `${s.node}/${s.storage}`,
                  used: s.maxdisk
                    ? Math.round(((s.disk ?? 0) / s.maxdisk) * 100)
                    : 0,
                })}
              </li>
            ))}
          </ul>
          <ul className="max-h-72 divide-y divide-border overflow-y-auto text-sm">
            {inv.guests.map((g) => (
              <li
                key={g.vmid}
                className="flex flex-wrap items-center gap-2 py-1"
              >
                <span className="tabular-nums text-muted-foreground">
                  {g.vmid}
                </span>
                <span className="break-all">{g.name}</span>
                <Badge variant={g.status === 'running' ? 'success' : 'outline'}>
                  {g.status}
                </Badge>
                {g.server_id ? (
                  <Link
                    to="/nodes"
                    className="ml-auto text-xs underline underline-offset-4"
                  >
                    {t('server', { name: g.server_name })}
                  </Link>
                ) : null}
              </li>
            ))}
          </ul>
        </>
      ) : null}
      {connected ? <ProxmoxBackups /> : null}
      <ConfirmDialog
        open={confirm}
        onOpenChange={setConfirm}
        title={t('disconnect')}
        description={t('disconnectConfirm')}
        confirmLabel={t('disconnect')}
        pending={disconnect.isPending}
        error={disconnect.error?.message ?? null}
        onConfirm={() =>
          disconnect.mutate(undefined, { onSuccess: () => setConfirm(false) })
        }
      />
    </section>
  )
}

// ref: 44be37e2ed62
