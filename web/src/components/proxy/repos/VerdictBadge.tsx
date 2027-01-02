import { Badge } from '@/components/ui/badge'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import type { ProxyVerdict } from '../../../queries/proxyRepos'

const VARIANT = {
  passed: 'success',
  failed: 'destructive',
  could_not_check: 'warning',
} as const

export function VerdictBadge({ verdict }: { verdict?: ProxyVerdict }) {
  const t = useUntypedNamespaceT('proxyRepos')
  if (!verdict) return <Badge variant="muted">{t('verdict.none')}</Badge>
  return <Badge variant={VARIANT[verdict]}>{t(`verdict.${verdict}`)}</Badge>
}

// ref: fb5ea608ddbf
