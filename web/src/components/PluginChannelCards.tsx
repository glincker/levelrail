import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { PlugGlassIcon } from '@thesvg/ui-react'
import { Field, FieldError, FieldHint, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { devModeQueryOptions } from '../queries/devMode'
import { pluginChannelKindsQueryOptions } from '../queries/pluginChannelKinds'
import type { NotificationChannelKind } from '../types/notificationChannel'
import { BrandTile } from './BrandLogoBadge'
import { isBrandIconName } from './BrandIcon'
import { pluginKindName } from './notificationChannelKind'
import { PresetCards } from './schedule/PresetCards'

const MARKETPLACE_HREF = '/settings/plugins?category=notification#marketplace'

/** Installed notification plugins as channel kind cards. */
export function PluginChannelCards({
  value,
  onChange,
}: Readonly<{
  value: NotificationChannelKind
  onChange: (kind: NotificationChannelKind) => void
}>) {
  const { t } = useTranslation('pluginChannels')
  const { data: mode } = useQuery(devModeQueryOptions())
  const enabled = mode?.experimental.includes('plugins') ?? false
  const { data: kinds, error } = useQuery({
    ...pluginChannelKindsQueryOptions(),
    enabled,
  })

  if (!enabled) return null
  if (error) {
    return (
      <p role="alert" className="text-xs text-destructive">
        {t('loadFailed')}
      </p>
    )
  }
  if (!kinds) return null
  if (kinds.length === 0) {
    return (
      <p className="text-xs text-muted-foreground">
        {t('none')}{' '}
        <a className="font-medium underline" href={MARKETPLACE_HREF}>
          {t('browse')}
        </a>
      </p>
    )
  }
  return (
    <div className="space-y-1.5">
      <p className="text-xs font-medium">{t('heading')}</p>
      <PresetCards
        ariaLabel={t('heading')}
        className="grid-cols-2 sm:grid-cols-3 lg:grid-cols-3"
        value={value}
        onChange={(id) => {
          onChange(id as NotificationChannelKind)
        }}
        cards={kinds.map((k) => ({
          id: `plugin:${k.name}`,
          label: k.name,
          caption: k.running ? k.description : t('notRunning'),
          icon: isBrandIconName(k.name) ? (
            <BrandTile name={k.name} label={k.name} size="xs" />
          ) : (
            <PlugGlassIcon className="size-5" aria-hidden="true" />
          ),
        }))}
      />
    </div>
  )
}

/** The credential a plugin channel stores sealed. */
export function PluginCredentialField({
  id,
  kind,
  value,
  error,
  onChange,
}: Readonly<{
  id: string
  kind: NotificationChannelKind
  value: string
  error?: string
  onChange: (value: string) => void
}>) {
  const { t } = useTranslation('pluginChannels')
  const { data: kinds } = useQuery(pluginChannelKindsQueryOptions())
  const name = pluginKindName(kind)
  const stopped = kinds?.some((k) => k.name === name && !k.running)
  return (
    <Field>
      <FieldLabel htmlFor={id}>{t('credentialLabel', { name })}</FieldLabel>
      <Input
        id={id}
        type="password"
        autoComplete="off"
        value={value}
        aria-invalid={Boolean(error)}
        onChange={(e) => {
          onChange(e.target.value)
        }}
      />
      <FieldError errors={[error ? { message: error } : undefined]} />
      <FieldHint>{t('credentialHint')}</FieldHint>
      {stopped ? (
        <p role="alert" className="text-xs text-destructive">
          {t('stoppedHint')}{' '}
          <a className="font-medium underline" href="/settings/plugins">
            {t('openPlugins')}
          </a>
        </p>
      ) : null}
    </Field>
  )
}

// ref: bbef78dc5585
