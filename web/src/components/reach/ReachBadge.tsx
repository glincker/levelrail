import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import type { Reach } from '../../queries/appReach'

const VARIANT: Record<Reach, 'success' | 'warning' | 'muted' | 'destructive'> =
  {
    nobody: 'destructive',
    machine: 'muted',
    local: 'success',
    addresses: 'success',
    internet: 'warning',
    unknown: 'warning',
  }

/** Who one address answers to, in two or three words. */
export function ReachBadge({ reach }: { reach: Reach }) {
  const { t } = useTranslation('appReach')
  return <Badge variant={VARIANT[reach]}>{t(`reach.${reach}`)}</Badge>
}
