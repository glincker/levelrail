import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Sparkline } from '@/components/kit/Sparkline'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { NativeSelect } from '@/components/ui/native-select'
import { toast } from '@/components/ui/toast'
import type { NetworkDevice } from '../../queries/networkDevices'
import {
  useDeviceSnmp,
  useDeviceSnmpHistory,
  useSaveDeviceSnmp,
  type SnmpSettings,
} from '../../queries/deviceSnmp'

const EMPTY: SnmpSettings = {
  version: '2c',
  username: '',
  auth_protocol: 'SHA256',
  priv_protocol: 'AES',
  secret: '',
  priv_secret: '',
}

function SetupDialog({
  device,
  onClose,
}: Readonly<{ device: NetworkDevice; onClose: () => void }>) {
  const { t } = useTranslation('deviceSnmp')
  const save = useSaveDeviceSnmp(device.id)
  const [form, setForm] = useState(EMPTY)
  const v3 = form.version === '3'
  const field = (key: 'username' | 'secret' | 'priv_secret', type = 'text') => (
    <label className="block space-y-1 text-sm">
      {t(key === 'secret' && !v3 ? 'community' : key)}
      <Input
        type={type}
        value={form[key]}
        onChange={(e) => setForm({ ...form, [key]: e.target.value })}
      />
    </label>
  )
  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
      size="sm"
      title={t('setupTitle', { name: device.name })}
    >
      <form
        className="space-y-3"
        onSubmit={(e) => {
          e.preventDefault()
          save.mutate(form, {
            onSuccess: onClose,
            onError: (err) =>
              toast.add({
                title: t('failed'),
                description: err.message,
                type: 'error',
              }),
          })
        }}
      >
        <NativeSelect
          aria-label={t('version')}
          value={form.version}
          onChange={(e) =>
            setForm({
              ...form,
              version: e.target.value as SnmpSettings['version'],
            })
          }
        >
          <option value="2c">SNMP v2c</option>
          <option value="3">SNMP v3</option>
        </NativeSelect>
        {v3 ? field('username') : null}
        {field('secret', 'password')}
        {v3 ? field('priv_secret', 'password') : null}
        <ModalFooter>
          <Button
            type="submit"
            size="sm"
            disabled={!form.secret || save.isPending}
          >
            {t('save')}
          </Button>
        </ModalFooter>
      </form>
    </ModalShell>
  )
}

function History({ id }: Readonly<{ id: string }>) {
  const { t } = useTranslation('deviceSnmp')
  const { data } = useDeviceSnmpHistory(id, true)
  if (!data) return null
  const series = [
    { key: 'supplyHistory', values: data.map((s) => s.supply_percent) },
    { key: 'tempHistory', values: data.map((s) => s.temp_celsius) },
  ] as const
  return (
    <>
      {series.map(({ key, values }) => {
        const present = values.filter((v) => v >= 0)
        return present.length > 1 ? (
          <div key={key} className="space-y-1">
            <p className="text-xs text-muted-foreground">{t(key)}</p>
            <Sparkline
              values={present}
              width="fill"
              tone="neutral"
              ariaLabel={t(key)}
            />
          </div>
        ) : null
      })}
    </>
  )
}

function DeviceReport({ device }: Readonly<{ device: NetworkDevice }>) {
  const { t } = useTranslation('deviceSnmp')
  const { data } = useDeviceSnmp(device.id)
  const [setup, setSetup] = useState(false)
  if (!data) return null
  const up = data.interfaces.filter((i) => i.up).length
  return (
    <li className="space-y-1 rounded-lg border border-border p-3 text-sm">
      <div className="flex items-center gap-2">
        <span className="flex-1 font-medium">{device.name}</span>
        <Button size="sm" variant="outline" onClick={() => setSetup(true)}>
          {t(data.configured ? 'edit' : 'setup')}
        </Button>
      </div>
      {data.error ? <p className="text-tone-danger">{t('noAnswer')}</p> : null}
      {data.configured && !data.error ? (
        <>
          <p className="text-muted-foreground">
            {t('summary', {
              days: Math.floor(data.uptime_seconds / 86_400),
              up,
              total: data.interfaces.length,
            })}
          </p>
          {data.supplies.map((s) => (
            <p key={s.name} className={s.warn ? 'text-tone-danger' : ''}>
              {s.name}: {s.percent < 0 ? t('unknown') : `${s.percent}%`}
            </p>
          ))}
          {data.temperatures.length ? (
            <p
              className={
                data.temperatures.some((x) => x.warn) ? 'text-tone-danger' : ''
              }
            >
              {data.temperatures.map((x) => `${x.celsius} °C`).join(', ')}
            </p>
          ) : null}
        </>
      ) : null}
      {data.configured ? <History id={device.id} /> : null}
      {setup ? (
        <SetupDialog device={device} onClose={() => setSetup(false)} />
      ) : null}
    </li>
  )
}

// SNMP readings of switches, routers and printers.
export function SnmpPanel({ devices }: Readonly<{ devices: NetworkDevice[] }>) {
  const { t } = useTranslation('deviceSnmp')
  if (!devices.length) return null
  return (
    <section className="space-y-2">
      <h2 className="text-sm font-medium">{t('title')}</h2>
      <ul className="grid gap-2 sm:grid-cols-2">
        {devices.map((d) => (
          <DeviceReport key={d.id} device={d} />
        ))}
      </ul>
    </section>
  )
}

// ref: 89fb2d5a46ee
