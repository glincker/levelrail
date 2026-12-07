import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { formatAbsoluteTime } from '../../lib/relativeTime'
import type { NodeResource } from '../../types/nodeDetail'

const VARIANT = {
  missing: 'warning',
  destroying: 'warning',
  destroyed: 'destructive',
  suspended: 'warning',
} as const

type Code = keyof typeof VARIANT

function isCode(c: string): c is Code {
  return c in VARIANT
}

// Shown only when the provider reports a problem with the machine behind the node.
export function ProviderWarningChip({
  node,
}: Readonly<{
  node: Pick<NodeResource, 'provider_warning' | 'provider_missing_since'>
}>) {
  const { t } = useTranslation('nodes')
  const code = node.provider_warning
  if (!code || !isCode(code)) return null
  const since = node.provider_missing_since
  return (
    <Badge
      variant={VARIANT[code]}
      title={
        since
          ? t('providerWarning.since', { when: formatAbsoluteTime(since) })
          : undefined
      }
    >
      {t(`providerWarning.${code}`)}
    </Badge>
  )
}

// ref: eaf7f7d1e4de
