import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useUntypedNamespaceT } from '../../i18n/untypedNamespaceT'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import {
  PresetCards as PresetCardGroup,
  type PresetCard,
} from '../schedule/PresetCards'
import { BrandTile } from '../BrandLogoBadge'
import type { DatabaseEngineInfo } from '../../queries/databaseEngines'
import { PRESETS, commonEngineIds, type PresetId } from './logic'

const MORE_ID = '__more__'

export function EngineCards({
  engines,
  value,
  onChange,
}: Readonly<{
  engines: readonly DatabaseEngineInfo[]
  value: string
  onChange: (id: string) => void
}>) {
  const { t } = useTranslation('databases')
  const tx = useUntypedNamespaceT('databases')
  const [showMore, setShowMore] = useState(false)
  const common = commonEngineIds(engines.map((e) => e.id))
  const commonEngines = common.flatMap((id) =>
    engines.filter((e) => e.id === id),
  )
  const rest = engines.filter((e) => !common.includes(e.id))
  const moreSelected = showMore || !common.includes(value)
  const cards: PresetCard[] = commonEngines.map((e) => ({
    id: e.id,
    label: e.label,
    caption: t(`flow.engines.${e.id}`, { defaultValue: '' }),
    icon: <BrandTile name={e.id} label={e.label} size="sm" />,
  }))
  if (rest.length > 0) {
    cards.push({
      id: MORE_ID,
      label: tx('flow.moreEngines.label'),
      caption: tx('flow.moreEngines.caption'),
    })
  }
  return (
    <div className="min-w-0 space-y-2">
      <PresetCardGroup
        ariaLabel={t('flow.engine')}
        className="grid-cols-2 sm:grid-cols-3 lg:grid-cols-3"
        value={moreSelected && rest.length > 0 ? MORE_ID : value}
        cards={cards}
        onChange={(id) => {
          if (id === MORE_ID) {
            setShowMore(true)
            return
          }
          setShowMore(false)
          onChange(id)
        }}
      />
      {moreSelected && rest.length > 0 ? (
        <Select
          value={rest.some((e) => e.id === value) ? value : null}
          onValueChange={(v) => {
            if (v) onChange(v)
          }}
        >
          <SelectTrigger aria-label={tx('flow.otherEngine')} className="w-full">
            <SelectValue placeholder={tx('flow.otherEngine')}>
              {(v: string) => engines.find((e) => e.id === v)?.label ?? v}
            </SelectValue>
          </SelectTrigger>
          <SelectContent>
            {rest.map((e) => (
              <SelectItem key={e.id} value={e.id}>
                {e.label}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      ) : null}
    </div>
  )
}

export function PresetCards({
  value,
  onChange,
}: Readonly<{ value: PresetId; onChange: (id: PresetId) => void }>) {
  const { t } = useTranslation('databases')
  return (
    <PresetCardGroup
      ariaLabel={t('flow.size')}
      className="grid-cols-3 lg:grid-cols-3"
      value={value}
      cards={PRESETS.map((p) => ({
        id: p.id,
        label: t(`flow.presets.${p.id}`),
        caption: t('flow.presetSpec', { memory: p.memoryMiB, cpus: p.cpus }),
      }))}
      onChange={(id) => {
        const next = PRESETS.find((p) => p.id === id)
        if (next) onChange(next.id)
      }}
    />
  )
}
