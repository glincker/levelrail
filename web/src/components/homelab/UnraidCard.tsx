import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Input } from '@/components/ui/input'
import { useAbilities } from '../../hooks/useAbilities'
import {
  useConnectUnraid,
  useDisconnectUnraid,
  useUnraidConnection,
  useUnraidStatus,
  type UnraidConnect,
} from '../../queries/unraid'
import { BrandIcon } from '../BrandIcon'

const FIELDS = [
  { id: 'url', label: 'url', type: 'url' },
  { id: 'api_key', label: 'apiKey', type: 'password' },
  { id: 'fingerprint', label: 'fingerprint', type: 'text' },
] as const

const EMPTY: UnraidConnect = { url: '', api_key: '', fingerprint: '' }

/** Unraid array, parity and share state. */
export function UnraidCard() {
  const { t } = useTranslation('unraid')
  const { can } = useAbilities()
  const connection = useUnraidConnection(can('root'))
  const connected = connection.data?.connected === true
  const status = useUnraidStatus(connected)
  const connect = useConnectUnraid()
  const disconnect = useDisconnectUnraid()
  const [open, setOpen] = useState(false)
  const [forget, setForget] = useState(false)
  const [form, setForm] = useState(EMPTY)
  if (!connection.data) return null
  const data = status.data

  return (
    <section
      aria-label={t('title')}
      className="glinr-surface space-y-2 p-(--glinr-card-pad)"
    >
      <header className="flex flex-wrap items-center gap-2">
        <BrandIcon name="unraid" className="size-5" />
        <h2 className="text-sm font-semibold">{t('title')}</h2>
        {connection.data.url ? (
          <span className="text-xs break-all text-muted-foreground">
            {connection.data.url}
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
      {connected && status.error ? (
        <p role="alert" className="text-xs text-tone-danger">
          {status.error.message}
        </p>
      ) : null}
      {connected && data ? (
        <div className="space-y-1 text-sm">
          <p>
            {t('array', { state: data.state })}.{' '}
            {t('parity', { status: data.parity.status })}
          </p>
          {data.problems.length === 0 ? (
            <p className="text-xs text-tone-success">{t('healthy')}</p>
          ) : (
            <ul className="text-xs text-tone-danger">
              {data.problems.map((p) => (
                <li key={p}>{p}</li>
              ))}
            </ul>
          )}
          <p className="text-xs break-words text-muted-foreground">
            {t('shares')}: {data.shares.map((s) => s.name).join(', ')}
          </p>
          <Link
            to="/settings/network-shares"
            className="text-xs underline underline-offset-4"
          >
            {t('useShare')}
          </Link>
        </div>
      ) : null}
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

// ref: c623f2de8495
