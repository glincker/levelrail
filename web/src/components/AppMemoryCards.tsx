import { useTranslation } from 'react-i18next'
import { APP_SIZES } from '../lib/appSizes'
import { PresetCards, type PresetCard } from './schedule/PresetCards'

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
  const cards: PresetCard[] = APP_SIZES.map((s) => ({
    id: String(s.memoryMiB),
    label: t(`sizes.${s.id}`),
    caption: caption(s.memoryMiB),
  }))
  const extra = !APP_SIZES.some((s) => s.memoryMiB === detectedMiB)
  if (extra) {
    cards.unshift({
      id: String(detectedMiB),
      label: t('sizes.detected'),
      caption: caption(detectedMiB),
    })
  }
  return (
    <PresetCards
      ariaLabel={t('sizes.label')}
      className={
        extra ? 'sm:grid-cols-4 lg:grid-cols-4' : 'grid-cols-3 lg:grid-cols-3'
      }
      cards={cards}
      value={String(value)}
      onChange={(id) => {
        onChange(Number(id))
      }}
    />
  )
}
