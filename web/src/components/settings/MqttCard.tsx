import { formatDateTime } from '@/lib/formatDate'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { NetworkGlassIcon } from '@thesvg/ui-react'
import { SettingsSection } from '@/components/settingsKit/SettingsSection'
import { Input } from '@/components/ui/input'
import { toast } from '@/components/ui/toast'
import { RuntimeSettingRow } from './RuntimeSettingRow'
import { useRuntimeSettings } from '../../queries/runtimeSettings'
import {
  useMqttStatus,
  usePublishMqtt,
  useSetMqttPassword,
} from '../../queries/mqtt'

const MQTT_SETTINGS = [
  'mqtt.enabled',
  'mqtt.host',
  'mqtt.port',
  'mqtt.tls',
  'mqtt.username',
  'mqtt.topic_prefix',
  'mqtt.discovery_prefix',
  'mqtt.publish_interval',
]

// Publisher of server, app, backup and UPS state for Home Assistant.
export function MqttCard() {
  const { t } = useTranslation('mqtt')
  const status = useMqttStatus()
  const settings = useRuntimeSettings(MQTT_SETTINGS)
  const savePassword = useSetMqttPassword()
  const publish = usePublishMqtt()
  const [password, setPassword] = useState('')
  const data = status.data
  if (!data) return null

  const fail = (err: Error) =>
    toast.add({ title: t('failed'), description: err.message, type: 'error' })
  const state = data.enabled ? t('on') : t('off')

  return (
    <SettingsSection
      id="mqtt"
      icon={<NetworkGlassIcon className="size-5" />}
      title={t('title')}
      info={t('description')}
      summary={[state, data.broker].filter(Boolean).join(', ')}
      attention={data.error ? { label: data.error } : undefined}
      status={
        <Badge variant={data.enabled && !data.error ? 'success' : 'outline'}>
          {state}
        </Badge>
      }
      keywords={t('keywords')}
    >
      <div className="space-y-3 p-4">
        <div className="flex flex-wrap items-center gap-x-4 gap-y-1 text-sm">
          <span>{t('entities', { count: data.entities })}</span>
          {data.published_at ? (
            <span>
              {t('published', {
                when: formatDateTime(data.published_at),
              })}
            </span>
          ) : null}
          {data.error ? (
            <span className="text-tone-danger">{data.error}</span>
          ) : null}
        </div>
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
          <Button
            type="button"
            variant="outline"
            writeAction
            disabled={!data.enabled || publish.isPending}
            onClick={() => publish.mutate(undefined, { onError: fail })}
          >
            {t('publish')}
          </Button>
        </form>
        {data.states.length > 0 ? (
          <details className="text-xs">
            <summary className="cursor-pointer">{t('preview')}</summary>
            <ul className="mt-1 max-h-48 overflow-y-auto font-mono break-all">
              {data.states.map((s) => (
                <li key={s.topic}>
                  {s.topic} {s.payload}
                </li>
              ))}
            </ul>
          </details>
        ) : null}
      </div>
    </SettingsSection>
  )
}

// ref: 8671fe6dcc01
