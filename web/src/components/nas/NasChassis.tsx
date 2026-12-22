import { useTranslation } from 'react-i18next'
import { cn } from '@/lib/utils'
import { formatSize } from '../../lib/format'
import type { NasHealth } from '../../queries/nas'
import { BrandIcon } from '../BrandIcon'
import { FillBar } from '../kit/FillBar'
import { StatusShape } from '../kit/StatusShape'
import { LEVEL_STATE, LEVEL_TONE, toLevel } from './nasModel'

/** The NAS as it stands on the shelf: one caddy per reported drive, each with its own light. */
export function NasChassis({
  health,
  large = false,
}: Readonly<{ health?: NasHealth; large?: boolean }>) {
  const { t } = useTranslation('nas')
  const disks = health?.disks ?? []
  return (
    <div className={cn('w-fit max-w-full', !large && 'shrink-0')}>
      <div className="flex flex-col gap-2 rounded-lg bg-(--glinr-surface-sunken) p-2 shadow-(--glinr-elev-2) ring-1 ring-border">
        {disks.length === 0 ? (
          <p
            className={cn(
              'grid place-items-center rounded-md border border-dashed border-border text-center text-xs text-muted-foreground',
              large ? 'h-36 w-40' : 'h-20 w-24',
            )}
          >
            {t('noReading')}
          </p>
        ) : (
          <ul
            aria-label={t('bays')}
            className={cn('flex flex-wrap', large ? 'gap-2' : 'gap-1.5')}
          >
            {disks.map((d) => {
              const level = toLevel(d.level)
              return (
                <li
                  key={d.name}
                  className={cn(
                    'flex flex-col justify-between rounded-md bg-card text-xs ring-1 ring-border',
                    large ? 'h-36 w-28 p-2.5' : 'h-20 w-12 p-1.5',
                  )}
                >
                  <span className="flex items-center justify-between gap-1">
                    <StatusShape state={LEVEL_STATE[level]} />
                    {/* Release latch of the caddy. */}
                    <span
                      aria-hidden="true"
                      className={cn(
                        'h-1 rounded-full bg-foreground/20',
                        large ? 'w-8' : 'w-3.5',
                      )}
                    />
                  </span>
                  {large ? (
                    <span className="min-w-0">
                      <span className="block font-medium wrap-anywhere">
                        {d.name}
                      </span>
                      <span className="block wrap-anywhere text-muted-foreground">
                        {d.model}
                      </span>
                      <span
                        className={cn(
                          'block',
                          level === 'critical' && 'text-tone-danger',
                          level === 'warning' && 'text-tone-warning',
                          level === 'ok' && 'text-tone-success',
                        )}
                      >
                        {t(`state.${d.status}`, {
                          defaultValue: t('state.unknown'),
                        })}
                      </span>
                    </span>
                  ) : (
                    <span className="sr-only">
                      {d.name}, {t(`level.${level}`)}
                    </span>
                  )}
                  <span className="font-mono tabular-nums">
                    {d.temperature_c ? `${String(d.temperature_c)}°` : '?'}
                  </span>
                </li>
              )
            })}
          </ul>
        )}
        <div className="flex min-h-3 items-center px-0.5">
          {health?.system.model ? (
            // Cropped to the wordmark: the full square box renders it too small to read.
            <BrandIcon
              name="synology"
              mono
              viewBox="0 9 24 6"
              className={cn(
                'text-foreground',
                large ? 'h-4 w-16' : 'h-2.5 w-10',
              )}
            />
          ) : null}
        </div>
      </div>
      <div aria-hidden="true" className="flex justify-between px-3">
        <span className="h-1 w-4 rounded-b-sm bg-border" />
        <span className="h-1 w-4 rounded-b-sm bg-border" />
      </div>
    </div>
  )
}

/** Volumes as fill bars; `detail` adds state and free space. */
export function VolumeGauges({
  health,
  detail = false,
}: Readonly<{ health: NasHealth; detail?: boolean }>) {
  const { t } = useTranslation('nas')
  if (health.volumes.length === 0) {
    return <p className="text-xs text-muted-foreground">{t('volumes.none')}</p>
  }
  return (
    <ul className="flex flex-col gap-2 text-xs">
      {health.volumes.map((v) => {
        const level = toLevel(v.level)
        const sized = v.total_bytes > 0
        return (
          <li key={v.name} className="flex flex-col gap-1">
            <p className="flex justify-between gap-2">
              <span className="min-w-0 wrap-anywhere">{v.name}</span>
              <span className="shrink-0 tabular-nums">
                {sized
                  ? `${String(v.used_percent)}%`
                  : t('volumes.sizeUnknown')}
              </span>
            </p>
            {sized ? (
              <FillBar
                value={v.used_percent}
                label={t('volumes.used', {
                  name: v.name,
                  percent: v.used_percent,
                })}
                tone={level === 'ok' ? 'info' : LEVEL_TONE[level]}
              />
            ) : null}
            {detail ? (
              <p className="text-muted-foreground tabular-nums">
                {[
                  t(`state.${v.status}`, { defaultValue: t('state.unknown') }),
                  sized
                    ? t('volumes.free', {
                        free: formatSize(v.free_bytes),
                        total: formatSize(v.total_bytes),
                      })
                    : null,
                ]
                  .filter(Boolean)
                  .join(' · ')}
              </p>
            ) : null}
          </li>
        )
      })}
    </ul>
  )
}

// ref: e82343e8d759
