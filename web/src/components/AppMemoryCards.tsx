import { useTranslation } from 'react-i18next'
import { sizeLabelKey } from '../lib/appSizes'
import { useAppSizes } from '../queries/sizePresets'
import { PresetCards, type PresetCard } from './schedule/PresetCards'

const DETECTED = '__detected'

/** Memory sizes as cards, led by the amount detected for this repository when no size matches it. */
export function AppMemoryCards({
  value,
  detectedMiB,
  onChange,
}: {
  /** Current memory in MiB. */
  value: number
  detectedMiB: number
  onChange: (memoryMiB: number) => void
}) {
  const { t } = useTranslation('appRows')
  const caption = (memory: number) => t('sizes.memory', { memory })
  const { sizes, failed } = useAppSizes()
  // Keyed by name: two presets may share a memory size.
  const cards: PresetCard[] = sizes.map((s) => {
    const key = sizeLabelKey(s.id)
    return {
      id: s.id,
      label: key ? t(key) : s.id,
      caption: caption(s.memoryMiB),
    }
  })
  const extra = !sizes.some((s) => s.memoryMiB === detectedMiB)
  if (extra) {
    cards.unshift({
      id: DETECTED,
      label: t('sizes.detected'),
      caption: caption(detectedMiB),
    })
  }
  const selected =
    sizes.find((s) => s.memoryMiB === value)?.id ??
    (value === detectedMiB ? DETECTED : '')
  return (
    <div className="space-y-2">
      <PresetCards
        ariaLabel={t('sizes.label')}
        className={
          cards.length === 3
            ? 'grid-cols-3 lg:grid-cols-3'
            : 'sm:grid-cols-4 lg:grid-cols-4'
        }
        cards={cards}
        value={selected}
        onChange={(id) => {
          onChange(sizes.find((s) => s.id === id)?.memoryMiB ?? detectedMiB)
        }}
      />
      {failed ? (
        <p role="status" className="text-xs text-muted-foreground">
          {t('sizes.fallback')}
        </p>
      ) : null}
    </div>
  )
}
