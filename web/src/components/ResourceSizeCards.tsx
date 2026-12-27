import { useTranslation } from 'react-i18next'
import { sizeLabelKey, type AppSize } from '../lib/appSizes'
import { useAppSizes } from '../queries/sizePresets'
import { PresetCards } from './schedule/PresetCards'

// Not a name an operator can collide with by calling a preset "none".
const NO_LIMIT = '__none'

interface LimitValues {
  memoryEnabled: boolean
  memoryMib: string
  cpuEnabled: boolean
  cpuCores: string
}

function selectedSize(v: LimitValues, sizes: readonly AppSize[]): string {
  if (!v.memoryEnabled && !v.cpuEnabled) return NO_LIMIT
  if (!v.memoryEnabled || !v.cpuEnabled) return ''
  return (
    sizes.find(
      (s) =>
        s.memoryMiB === Number(v.memoryMib) && s.cpus === Number(v.cpuCores),
    )?.id ?? ''
  )
}

/** One click sizes for the memory and CPU limits, plus a plain sentence for what will be saved. */
export function ResourceSizeCards({
  values,
  onPick,
}: {
  values: LimitValues
  /** null clears both limits. */
  onPick: (size: AppSize | null) => void
}) {
  const { t } = useTranslation('appRows')
  const { sizes, failed } = useAppSizes()
  const label = (id: string) => {
    const key = sizeLabelKey(id)
    return key ? t(key) : id
  }
  const memory = Number(values.memoryMib)
  const cpus = Number(values.cpuCores)
  const incomplete =
    (values.memoryEnabled && !(memory > 0)) ||
    (values.cpuEnabled && !(cpus > 0))
  const summary = values.memoryEnabled
    ? values.cpuEnabled
      ? 'both'
      : 'memoryOnly'
    : values.cpuEnabled
      ? 'cpuOnly'
      : 'none'
  return (
    <div className="space-y-2">
      <PresetCards
        ariaLabel={t('sizes.label')}
        className="sm:grid-cols-4 lg:grid-cols-4"
        value={selectedSize(values, sizes)}
        cards={[
          ...sizes.map((s) => ({
            id: s.id,
            label: label(s.id),
            caption: t('sizes.spec', { memory: s.memoryMiB, cpus: s.cpus }),
          })),
          {
            id: NO_LIMIT,
            label: t('sizes.none'),
            caption: t('sizes.noneHint'),
          },
        ]}
        onChange={(id) => {
          onPick(sizes.find((s) => s.id === id) ?? null)
        }}
      />
      {failed ? (
        <p role="status" className="text-xs text-muted-foreground">
          {t('sizes.fallback')}
        </p>
      ) : null}
      <p className="text-sm text-muted-foreground" aria-live="polite">
        {incomplete
          ? t('sizes.summary.incomplete')
          : t(`sizes.summary.${summary}`, { memory, cpus })}
      </p>
    </div>
  )
}
