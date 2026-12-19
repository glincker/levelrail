import { useTranslation } from 'react-i18next'
import { TONE } from '@/components/kit/tone'
import { cn } from '@/lib/utils'
import { isBuilderPressure, pressureTone } from '../../lib/builderFormat'
import type { Builder } from '../../queries/builders'
import { BuilderCardView } from './BuilderCardView'
import { BuildTierSelect } from './BuildTierSelect'

export function PressureDot({ pressure }: Readonly<{ pressure: string }>) {
  const { t } = useTranslation('nodes')
  const key = isBuilderPressure(pressure) ? pressure : 'unknown'
  return (
    <span
      className={cn(
        'inline-flex items-center gap-1 text-xs',
        TONE[pressureTone(key)].text,
      )}
    >
      <span
        aria-hidden="true"
        className={cn('size-1.5 rounded-full', TONE[pressureTone(key)].solid)}
      />
      {t('builders.pressure.label', { level: t(`builders.pressure.${key}`) })}
    </span>
  )
}

// The live card: the pure view plus the tier select that writes through the API.
export function BuilderCard({ builder: b }: Readonly<{ builder: Builder }>) {
  const { t } = useTranslation('nodes')
  return (
    <BuilderCardView
      builder={b}
      tierSlot={
        <BuildTierSelect
          id={`builder-tier-${b.id}`}
          nodeId={b.id}
          value={b.tier}
          label={t('builders.tierFor', { name: b.name })}
          className="w-32"
        />
      }
    />
  )
}
