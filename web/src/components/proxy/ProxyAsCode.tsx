import { CodeGlassIcon, CopyGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { proxyAsCodeYaml, proxyDriftFiles } from '../../lib/proxyAsCode'
import type { ProxyIntegration } from '../../queries/proxyIntegration'

// Copies the managed proxy as a ProxyIntegration document and flags files that drifted from it.
export function ProxyAsCode({ data }: { data: ProxyIntegration }) {
  const t = useUntypedNamespaceT('proxyAsCode')
  const drift = proxyDriftFiles(data)

  const copy = () => {
    void navigator.clipboard.writeText(proxyAsCodeYaml(data.settings)).then(
      () => toast.add({ title: t('copied'), type: 'success' }),
      () => toast.add({ title: t('copyFailed'), type: 'error' }),
    )
  }

  return (
    <div className="flex flex-wrap items-center gap-2 text-sm">
      <Button type="button" variant="outline" size="sm" onClick={copy}>
        <CodeGlassIcon className="size-4" aria-hidden="true" />
        {t('export')}
        <CopyGlassIcon className="size-4" aria-hidden="true" />
      </Button>
      {drift.length > 0 ? (
        <>
          <Badge variant="warning">{t('drift', { count: drift.length })}</Badge>
          <span className="min-w-0 break-all font-mono text-xs text-muted-foreground">
            {drift.join(', ')}
          </span>
        </>
      ) : (
        <Badge variant="muted">{t('inSync')}</Badge>
      )}
    </div>
  )
}

// ref: a3aec5e038f5
