import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { isHiddenError } from '@/lib/attentionIncomplete'
import { LoadError } from '@/components/LoadError'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { NetworkGlassIcon } from '@thesvg/ui-react'
import { SettingsSection } from '@/components/settingsKit/SettingsSection'
import { RuntimeSettingRow } from './RuntimeSettingRow'
import { useRuntimeSettings } from '../../queries/runtimeSettings'
import { useSyslogLines, useSyslogStatus } from '../../queries/syslog'
import { formatDateTime, formatTime } from '@/lib/formatDate'

const SYSLOG_SETTINGS = [
  'syslog.enabled',
  'syslog.listen',
  'syslog.allowed_sources',
  'syslog.max_lines_per_second',
]

// Receiver for logs from routers, NAS boxes and other LAN devices.
export function SyslogCard() {
  const { t } = useTranslation('syslog')
  const status = useSyslogStatus()
  const settings = useRuntimeSettings(SYSLOG_SETTINGS)
  const [query, setQuery] = useState('')
  const [shown, setShown] = useState(false)
  const lines = useSyslogLines(query, shown)
  const data = status.data
  if (!data) {
    if (!status.error || isHiddenError(status.error)) return null
    return (
      <SettingsSection
        id="syslog"
        icon={<NetworkGlassIcon className="size-5" />}
        title={t('title')}
        attention={{ label: status.error.message }}
        keywords={t('keywords')}
      >
        <div className="p-4">
          <LoadError
            error={status.error}
            onRetry={() => void status.refetch()}
          />
        </div>
      </SettingsSection>
    )
  }
  const state = data.listening ? t('on') : t('off')

  return (
    <SettingsSection
      id="syslog"
      icon={<NetworkGlassIcon className="size-5" />}
      title={t('title')}
      info={t('description')}
      summary={[state, data.listening].filter(Boolean).join(', ')}
      attention={data.error ? { label: data.error } : undefined}
      status={
        <Badge variant={data.listening ? 'success' : 'outline'}>{state}</Badge>
      }
      keywords={t('keywords')}
    >
      <div className="space-y-3 p-4">
        <p className="text-sm">
          {t('counts', {
            received: data.received,
            refused: data.dropped_source,
            limited: data.dropped_rate,
          })}
        </p>
        <ul className="text-xs text-muted-foreground">
          {data.senders.map((s) => (
            <li key={s.address}>
              {s.address} {formatDateTime(s.last_seen)}
            </li>
          ))}
        </ul>
        <div className="flex gap-2">
          <Input
            aria-label={t('search')}
            placeholder={t('search')}
            value={query}
            onChange={(e) => setQuery(e.target.value)}
          />
          <Button size="sm" variant="outline" onClick={() => setShown(true)}>
            {t('show')}
          </Button>
        </div>
        {shown && lines.data ? (
          <ul className="max-h-64 overflow-auto font-mono text-xs">
            {lines.data.entries.map((e, i) => (
              <li key={`${e.timestamp}-${i}`} className="break-all">
                {formatTime(e.timestamp)} {e.app} {e.message}
              </li>
            ))}
          </ul>
        ) : null}
      </div>
      {settings.data?.settings.map((setting) => (
        <RuntimeSettingRow key={setting.key} setting={setting} canEdit />
      ))}
    </SettingsSection>
  )
}

// ref: fea74c7fbd1f
