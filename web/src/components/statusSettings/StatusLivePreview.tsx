import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { SegmentedControl } from '@/components/ui/segmented-control'
import { LoadError } from '@/components/LoadError'
import { isHiddenLoadError } from '../../lib/apiError'
import { isValidAccent, isValidLogoUrl } from '../../lib/statusPageHelpers'
import {
  useStatusPreview,
  type StatusPageSettings,
  type StatusPreviewComponent,
} from '../../queries/statusPage'
import { AddRunningApps } from './AddRunningApps'
import { PREVIEW } from './previewPalette'
import '@/styles/status-preview-tokens.css'

function Bars({ days }: { days: StatusPreviewComponent['days'] }) {
  const list = days ?? []
  const width = list.length || 1
  return (
    <svg
      viewBox={`0 0 ${width} 10`}
      preserveAspectRatio="none"
      aria-hidden="true"
      className="mt-2 h-5 w-full"
    >
      {list.length === 0 ? (
        <rect width="1" height="10" className={PREVIEW.fill.none} />
      ) : (
        list.map((d, i) => (
          <rect
            key={d.date}
            x={i}
            width="0.75"
            height="10"
            className={PREVIEW.fill[d.status] ?? PREVIEW.fill.none}
          />
        ))
      )}
    </svg>
  )
}

// Same layout and colours as internal/statuspage/page.go, fed by the unsaved form.
export function StatusLivePreview({
  settings,
}: {
  settings: StatusPageSettings
}) {
  const { t } = useTranslation('statusPage')
  const { data, error, refetch } = useStatusPreview()
  const [mode, setMode] = useState<'light' | 'dark'>('light')
  const [size, setSize] = useState<'phone' | 'desktop'>('desktop')
  const p = PREVIEW
  const accent = settings.accent?.trim()
  const custom = accent && isValidAccent(accent) ? accent : undefined
  const logo = settings.logo_url?.trim()
  const status = data?.status ?? 'unknown'
  const components = data?.components ?? []
  const incidents = [
    ...(data?.incidents ?? []),
    ...(data?.maintenance ?? []),
  ].filter((i) => i.status !== 'resolved' && i.status !== 'completed')
  if (!data && error && !isHiddenLoadError(error)) {
    return (
      <LoadError
        title={t('preview.title')}
        error={error}
        onRetry={() => void refetch()}
      />
    )
  }
  return (
    <section aria-label={t('preview.title')} className="space-y-2">
      <div className="flex flex-wrap items-center gap-2">
        <h2 className="mr-auto text-sm font-semibold text-foreground">
          {t('preview.title')}
        </h2>
        <SegmentedControl
          aria-label={t('preview.theme')}
          value={mode}
          onValueChange={setMode}
          options={[
            { value: 'light', label: t('preview.light') },
            { value: 'dark', label: t('preview.dark') },
          ]}
        />
        <SegmentedControl
          aria-label={t('preview.width')}
          value={size}
          onValueChange={setSize}
          options={[
            { value: 'phone', label: t('preview.phone') },
            { value: 'desktop', label: t('preview.desktop') },
          ]}
        />
      </div>
      <div
        data-testid="status-preview"
        className={`sp-preview-${mode} mx-auto space-y-3 overflow-hidden rounded-lg border p-4 text-sm ${p.page} ${size === 'phone' ? 'max-w-72' : 'max-w-full'}`}
      >
        <svg aria-hidden="true" className="h-1 w-full">
          <rect
            width="100%"
            height="100%"
            fill={custom}
            className={custom ? undefined : p.accent}
          />
        </svg>
        <div className="flex items-center gap-3">
          {logo && isValidLogoUrl(logo) ? (
            <img src={logo} alt="" className="max-h-8 max-w-32" />
          ) : null}
          <p className="min-w-0 text-lg font-semibold break-words">
            {settings.title || data?.title}
          </p>
        </div>
        {settings.description ? (
          <p className={p.muted}>{settings.description}</p>
        ) : null}
        {settings.about ? (
          <p className="break-words whitespace-pre-line">{settings.about}</p>
        ) : null}
        <p
          className={`rounded-md border border-l-4 px-3 py-2 font-semibold ${p.card} ${p.edge[status] ?? p.edge.unknown}`}
        >
          {data?.status_text ?? t('preview.loading')}
        </p>
        {incidents.map((i) => (
          <div key={i.id} className={`rounded-md border p-3 ${p.card}`}>
            <p className="font-semibold break-words">{i.title}</p>
            <p className={`text-xs ${p.muted}`}>
              {t(`incidents.states.${i.status}`, { defaultValue: i.status })}
            </p>
          </div>
        ))}
        {components.map((c) => (
          <div key={c.name} className={`rounded-md border p-3 ${p.card}`}>
            <div className="flex flex-wrap justify-between gap-2">
              <span className="font-semibold break-words">{c.name}</span>
              <span className={`text-xs font-semibold ${p.muted}`}>
                {t(`status.${c.status}`, { defaultValue: c.status })}
              </span>
            </div>
            <Bars days={c.days} />
            <p className={`text-xs ${p.muted}`}>
              {c.uptime_90d === null
                ? t('settings.noData')
                : t('settings.uptime', { value: c.uptime_90d.toFixed(2) })}
            </p>
          </div>
        ))}
        {data && components.length === 0 ? (
          <div className="space-y-2">
            {[0, 1].map((i) => (
              <div
                key={i}
                aria-hidden="true"
                className={`h-14 rounded-md border border-dashed ${p.card}`}
              />
            ))}
            <p className={p.muted}>{t('preview.empty')}</p>
          </div>
        ) : null}
        {settings.powered_by ? (
          <p className={`text-xs ${p.muted}`}>{t('preview.credit')}</p>
        ) : null}
      </div>
      {data && components.length === 0 ? <AddRunningApps /> : null}
    </section>
  )
}

// ref: 4ce96ac85841
