import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { toast } from '@/components/ui/toast'
import { RuntimeSettingRow } from './RuntimeSettingRow'
import { useRuntimeSettings } from '../../queries/runtimeSettings'
import {
  useRestoreUps,
  useSetUpsPassword,
  useUpsStatus,
} from '../../queries/ups'

const UPS_SETTINGS = [
  'ups.enabled',
  'ups.host',
  'ups.port',
  'ups.name',
  'ups.username',
  'ups.shutdown_enabled',
  'ups.shutdown_charge_percent',
  'ups.shutdown_runtime',
  'ups.restore_delay',
]

// Battery state from a NUT server and the ordered stop it drives.
export function UpsCard() {
  const { t } = useTranslation('ups')
  const status = useUpsStatus()
  const settings = useRuntimeSettings(UPS_SETTINGS)
  const savePassword = useSetUpsPassword()
  const restore = useRestoreUps()
  const [password, setPassword] = useState('')
  const data = status.data
  if (!data) return null

  const fail = (err: Error) =>
    toast.add({ title: t('failed'), description: err.message, type: 'error' })

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex flex-wrap items-center gap-2">
          {t('title')}
          <Badge variant={data.phase === 'online' ? 'success' : 'outline'}>
            {t(`phase.${data.phase}`)}
          </Badge>
        </CardTitle>
        <CardDescription>{t('description')}</CardDescription>
      </CardHeader>
      <CardContent className="space-y-3">
        <div className="flex flex-wrap items-center gap-x-4 gap-y-1 text-sm">
          {data.model ? <span>{data.model}</span> : null}
          {data.charge_percent !== undefined ? (
            <span>{t('charge', { value: data.charge_percent })}</span>
          ) : null}
          {data.runtime_seconds !== undefined ? (
            <span>
              {t('runtime', {
                minutes: Math.floor(data.runtime_seconds / 60),
              })}
            </span>
          ) : null}
          {data.error ? (
            <span className="text-tone-danger">{data.error}</span>
          ) : null}
        </div>
        {data.stopped.length > 0 ? (
          <div className="flex flex-wrap items-center gap-2 text-sm">
            <span>{t('held', { names: data.stopped.join(', ') })}</span>
            <Button
              size="sm"
              variant="outline"
              disabled={restore.isPending}
              onClick={() => restore.mutate(undefined, { onError: fail })}
            >
              {t('restore')}
            </Button>
          </div>
        ) : null}
        {settings.data?.settings.map((setting) => (
          <RuntimeSettingRow key={setting.key} setting={setting} canEdit />
        ))}
        <form
          className="flex flex-wrap items-center gap-2"
          onSubmit={(e) => {
            e.preventDefault()
            savePassword.mutate(password, {
              onSuccess: () => {
                setPassword('')
                toast.add({ title: t('saved'), type: 'success' })
              },
              onError: fail,
            })
          }}
        >
          <Input
            type="password"
            autoComplete="off"
            className="max-w-xs"
            aria-label={t('password')}
            placeholder={data.has_password ? t('passwordSet') : t('password')}
            value={password}
            onChange={(e) => setPassword(e.target.value)}
          />
          <Button type="submit" disabled={!password || savePassword.isPending}>
            {t('save')}
          </Button>
        </form>
      </CardContent>
    </Card>
  )
}

export default UpsCard

// ref: da8138dbb284
