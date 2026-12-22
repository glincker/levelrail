import { useTranslation } from 'react-i18next'
import {
  DatabaseGlassIcon,
  ServerGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import { Progress } from '@/components/ui/progress'
import { SectionCard } from '@/components/ui/section-card'
import { StatusBadge } from '@/components/ui/status-badge'
import { cn } from '@/lib/utils'
import { formatBytes } from '../../lib/format'
import type { NasHealth } from '../../queries/nas'
import { TONE } from '../kit/tone'
import { LEVEL_TONE, toLevel, type NasLevel } from './nasModel'

const BAR: Record<NasLevel, string> = {
  ok: '[&_[data-slot=progress-indicator]]:bg-tone-success-solid',
  unknown: '[&_[data-slot=progress-indicator]]:bg-tone-neutral-solid',
  warning: '[&_[data-slot=progress-indicator]]:bg-tone-warning-solid',
  critical: '[&_[data-slot=progress-indicator]]:bg-tone-danger-solid',
}

function Notice({
  level,
  title,
  children,
}: Readonly<{ level: NasLevel; title: string; children: string }>) {
  const tone = TONE[LEVEL_TONE[level]]
  return (
    <div
      role="alert"
      className={cn(
        'flex items-start gap-2 rounded-lg border p-3 text-sm',
        tone.soft,
        tone.border,
      )}
    >
      <TriangleAlertGlassIcon
        aria-hidden="true"
        className={cn('mt-0.5 size-5 shrink-0', tone.text)}
      />
      <p className="min-w-0">
        <strong className={cn('font-semibold', tone.text)}>{title}</strong>{' '}
        {children}
      </p>
    </div>
  )
}

export function NasHealthPanel({ health }: Readonly<{ health: NasHealth }>) {
  const { t } = useTranslation('nas')
  if (!health.reachable) return null
  const partition = health.disks.filter(
    (d) => d.status === 'system_partition_failed',
  )
  return (
    <>
      {health.disks.length === 1 ? (
        <Notice level="warning" title={t('redundancy.title')}>
          {t('redundancy.body')}
        </Notice>
      ) : null}
      {partition.map((d) => (
        <Notice
          key={d.name}
          level="critical"
          title={t('partition.title', { disk: d.name })}
        >
          {t('partition.body')}
        </Notice>
      ))}
      {health.problems.length > 0 ? (
        <ul
          aria-label={t('problems')}
          className="list-inside list-disc text-xs text-muted-foreground"
        >
          {health.problems.map((p) => (
            <li key={p}>{p}</li>
          ))}
        </ul>
      ) : null}
      <div className="grid gap-(--glinr-page-gap) md:grid-cols-2">
        <SectionCard
          icon={<ServerGlassIcon />}
          title={t('disks.title', { count: health.disks.length })}
        >
          {health.disks.length === 0 ? (
            <p className="text-sm text-muted-foreground">{t('disks.none')}</p>
          ) : (
            <ul className="divide-y divide-border">
              {health.disks.map((d) => {
                const level = toLevel(d.level)
                return (
                  <li key={d.name} className="flex items-center gap-3 py-2">
                    <div className="min-w-0 flex-1">
                      <p className="font-medium">{d.name}</p>
                      <p className="text-xs break-words text-muted-foreground">
                        {[
                          d.model,
                          t(`state.${d.status}`, {
                            defaultValue: t('state.unknown'),
                          }),
                          d.health
                            ? t('disks.health', {
                                value: t(`state.${d.health}`, {
                                  defaultValue: t('state.unknown'),
                                }),
                              })
                            : null,
                        ]
                          .filter(Boolean)
                          .join(' · ')}
                      </p>
                    </div>
                    <span className="text-sm tabular-nums">
                      {d.temperature_c ? `${d.temperature_c} °C` : '?'}
                    </span>
                    <StatusBadge
                      tone={LEVEL_TONE[level]}
                      label={t(`level.${level}`)}
                    />
                  </li>
                )
              })}
            </ul>
          )}
        </SectionCard>
        <SectionCard icon={<DatabaseGlassIcon />} title={t('volumes.title')}>
          {health.volumes.length === 0 ? (
            <p className="text-sm text-muted-foreground">{t('volumes.none')}</p>
          ) : (
            <ul className="divide-y divide-border">
              {health.volumes.map((v) => {
                const level = toLevel(v.level)
                const sized = v.total_bytes > 0
                return (
                  <li key={v.name} className="space-y-1.5 py-2">
                    <div className="flex items-center gap-2">
                      <p className="min-w-0 flex-1 font-medium">{v.name}</p>
                      <StatusBadge
                        tone={LEVEL_TONE[level]}
                        label={t(`level.${level}`)}
                      />
                    </div>
                    {sized ? (
                      <Progress
                        value={v.used_percent}
                        aria-label={t('volumes.used', {
                          name: v.name,
                          percent: v.used_percent,
                        })}
                        className={BAR[level]}
                      />
                    ) : null}
                    <p className="text-xs text-muted-foreground tabular-nums">
                      {[
                        t(`state.${v.status}`, {
                          defaultValue: t('state.unknown'),
                        }),
                        sized
                          ? t('volumes.free', {
                              free: formatBytes(v.free_bytes),
                              total: formatBytes(v.total_bytes),
                            })
                          : t('volumes.sizeUnknown'),
                      ].join(' · ')}
                    </p>
                  </li>
                )
              })}
            </ul>
          )}
        </SectionCard>
      </div>
    </>
  )
}
