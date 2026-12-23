import { useTranslation } from 'react-i18next'
import type { Builder } from '../../queries/builders'
import { BuilderCardView } from './BuilderCardView'
import { BuildTierSelect } from './BuildTierSelect'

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
