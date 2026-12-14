import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'

const KNOWN = ['levelrail', 'other', 'unmanaged'] as const

// Unknown values from the API render as a neutral chip with the raw text.
export function ManagedByChip({ value }: Readonly<{ value: string }>) {
  const { t } = useTranslation('cloudflareHub')
  if (value === '') return null
  const known = (KNOWN as readonly string[]).includes(value)
  return (
    <Badge variant={value === 'levelrail' ? 'info' : 'muted'}>
      {known ? t(`managed.${value as (typeof KNOWN)[number]}`) : value}
    </Badge>
  )
}

// ref: b179abaa7b56
