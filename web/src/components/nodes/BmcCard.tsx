import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ServerGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Input } from '@/components/ui/input'
import { useAbilities } from '../../hooks/useAbilities'
import { useHubStepUp } from '../../hooks/useHubStepUp'
import {
  useBmcPower,
  useConnectBmc,
  useDisconnectBmc,
  useNodeBmc,
  type BmcConnect,
} from '../../queries/nodeBmc'

const FIELDS = [
  { id: 'url', label: 'url', type: 'url' },
  { id: 'username', label: 'username', type: 'text' },
  { id: 'password', label: 'password', type: 'password' },
  { id: 'fingerprint', label: 'fingerprint', type: 'text' },
] as const

const EMPTY: BmcConnect = {
  url: '',
  username: '',
  password: '',
  fingerprint: '',
}

/** Power, sensors and event log of a node's management controller. */
export function BmcCard({ nodeId }: { nodeId: string }) {
  const { t } = useTranslation('nodeBmc')
  const { can } = useAbilities()
  const [open, setOpen] = useState(false)
  const [form, setForm] = useState(EMPTY)
  const [forget, setForget] = useState(false)
  const [action, setAction] = useState<'on' | 'cycle' | null>(null)
  const [error, setError] = useState<string | null>(null)
  const bmc = useNodeBmc(nodeId, can('root'))
  const connect = useConnectBmc(nodeId)
  const disconnect = useDisconnectBmc(nodeId)
  const power = useBmcPower(nodeId)
  const stepUp = useHubStepUp('redfish', (e) =>
    setError(e instanceof Error ? e.message : String(e)),
  )
  const [name, setName] = useState('')
  if (!can('root')) return null
  const connected = bmc.data?.connected === true || bmc.isError
  const status = bmc.data?.status

  return (
    <section
      aria-label={t('title')}
      className="glinr-surface space-y-2 p-(--glinr-card-pad)"
    >
      <header className="flex flex-wrap items-center gap-2">
        <ServerGlassIcon className="size-5" />
        <h2 className="text-sm font-semibold">{t('title')}</h2>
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
      {bmc.error ? (
        <p role="alert" className="text-xs text-tone-danger">
          {bmc.error.message}
        </p>
      ) : null}
      {status ? (
        <div className="space-y-2 text-sm">
          <p>
            {status.model}.{' '}
            {t('power', { state: status.power, health: status.health })}
          </p>
          <div className="flex gap-2">
            {(['on', 'cycle'] as const).map((a) => (
              <Button
                key={a}
                type="button"
                size="sm"
                variant="outline"
                writeAction
                onClick={() => {
                  setError(null)
                  setName('')
                  setAction(a)
                }}
              >
                {t(a)}
              </Button>
            ))}
          </div>
          {status.sensors.length > 0 ? (
            <details>
              <summary className="cursor-pointer">{t('sensors')}</summary>
              <ul className="text-xs">
                {status.sensors.map((s) => (
                  <li key={`${s.kind}-${s.name}`}>
                    {s.name}: {s.reading ?? '-'} {s.health}
                  </li>
                ))}
              </ul>
            </details>
          ) : null}
          <details>
            <summary className="cursor-pointer">{t('events')}</summary>
            {status.events.length === 0 ? (
              <p className="text-xs">{t('noEvents')}</p>
            ) : (
              <ul className="text-xs break-words">
                {status.events.map((e, i) => (
                  <li key={`${e.created}-${i}`}>
                    {e.created} {e.severity} {e.message}
                  </li>
                ))}
              </ul>
            )}
          </details>
        </div>
      ) : null}
      <ConfirmDialog
        open={action !== null}
        onOpenChange={(o) => {
          if (!o) setAction(null)
        }}
        title={t('confirmTitle')}
        description={
          <span className="block space-y-2">
            <span className="block">{t('confirm')}</span>
            <label className="block space-y-1 text-xs">
              <span>{t('nodeName')}</span>
              <Input value={name} onChange={(e) => setName(e.target.value)} />
            </label>
          </span>
        }
        confirmLabel={action ? t(action) : ''}
        pending={power.isPending}
        error={error}
        onConfirm={() => {
          if (!action) return
          void stepUp.run(async () => {
            await power.mutateAsync({ action, confirm: name })
            setAction(null)
          })
        }}
      />
      {stepUp.dialog}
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

// ref: e6a6c21e2735
