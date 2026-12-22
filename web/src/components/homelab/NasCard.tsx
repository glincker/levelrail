import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { buttonVariants } from '@/components/ui/button'
import { StatusBadge } from '@/components/ui/status-badge'
import { cn } from '@/lib/utils'
import { BrandIcon } from '../BrandIcon'
import { FillBar } from '../kit/FillBar'
import { TONE } from '../kit/tone'
import { LEVEL_TONE, toLevel } from '../nas/nasModel'
import { nasUnitLevel, type NasUnit } from './homelabModel'
import { Card } from './parts'

export function NasCard({ unit }: Readonly<{ unit: NasUnit }>) {
  const { t } = useTranslation('homelab')
  const level = nasUnitLevel(unit)
  const health = unit.health
  return (
    <Card label={unit.host}>
      <div className="flex flex-wrap items-center gap-2">
        <BrandIcon name="synology" className="size-8 shrink-0" />
        <div className="min-w-0 flex-1 basis-32">
          <h3 className="font-semibold break-all">{unit.host}</h3>
          <p className="text-xs text-muted-foreground tabular-nums">
            {[
              health?.system.model,
              health?.system.temperature_c
                ? `${String(health.system.temperature_c)} °C`
                : null,
            ]
              .filter(Boolean)
              .join(' · ') || t('noReading')}
          </p>
        </div>
        <StatusBadge tone={LEVEL_TONE[level]} label={t(`level.${level}`)} />
      </div>

      {health && health.disks.length > 0 ? (
        <ul aria-label={t('bays')} className="grid grid-cols-4 gap-2">
          {health.disks.map((d) => {
            const tone = TONE[LEVEL_TONE[toLevel(d.level)]]
            return (
              <li
                key={d.name}
                className={cn(
                  'flex min-h-16 flex-col justify-between gap-1 rounded-md border p-2 text-xs',
                  tone.soft,
                  tone.border,
                )}
              >
                <span className="break-words">{d.name}</span>
                <span className={cn('font-medium tabular-nums', tone.text)}>
                  {d.temperature_c ? `${String(d.temperature_c)} °C` : '?'}
                </span>
                <span className="sr-only">
                  {t(`level.${toLevel(d.level)}`)}
                </span>
                <span
                  aria-hidden="true"
                  className={cn('h-1 rounded-full', tone.solid)}
                />
              </li>
            )
          })}
        </ul>
      ) : null}

      {health?.volumes.map((v) => (
        <div key={v.name} className="flex flex-col gap-1">
          <p className="flex justify-between gap-2 text-xs">
            <span>{v.name}</span>
            <span className="tabular-nums">
              {t('used', { percent: v.used_percent })}
            </span>
          </p>
          <FillBar
            value={v.used_percent}
            label={t('usedLabel', { name: v.name })}
            tone={v.level === 'ok' ? 'info' : LEVEL_TONE[toLevel(v.level)]}
          />
        </div>
      ))}

      <Link
        to="/storage/nas"
        search={{ host: unit.host }}
        className={cn(
          buttonVariants({ size: 'sm', variant: 'outline' }),
          'mt-auto self-start',
        )}
      >
        {t(unit.monitored ? 'openNas' : 'connectSnmp')}
      </Link>
    </Card>
  )
}

// ref: 29d68b6f81dc
