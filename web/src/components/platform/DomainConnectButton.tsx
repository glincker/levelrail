import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { LinkGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { useIsRoot } from '@/hooks/useIsRoot'
import {
  useDomainConnectStatus,
  useStartDomainConnect,
  type DomainConnectConflict,
  type DomainConnectKind,
} from '../../queries/domainConnect'
import { isCfUnavailable } from '../../queries/cloudflareApi'
import { LoadError } from '../LoadError'

const POLL_MS = Number(import.meta.env.VITE_DOMAIN_CONNECT_POLL_MS ?? 5_000)

function returnedFor(domain: string): boolean {
  const q = new URLSearchParams(window.location.search)
  return q.get('domain_connect') !== null && q.get('domain') === domain
}

// Optional one-click DNS setup. Hidden unless the feature is on, the caller is
// root and the domain's DNS provider supports it.
export function DomainConnectButton({
  domain,
  kind,
}: {
  domain: string
  kind: DomainConnectKind
}) {
  const { t } = useTranslation('previewDomain')
  const isRoot = useIsRoot()
  const [started, setStarted] = useState(() => returnedFor(domain))
  const [conflicts, setConflicts] = useState<DomainConnectConflict[]>([])
  const start = useStartDomainConnect()
  const status = useDomainConnectStatus(domain, kind, {
    enabled: isRoot && domain !== '',
    pollMs: started ? POLL_MS : false,
  })

  if (!isRoot) return null
  if (status.isError) {
    return isCfUnavailable(status.error) ? null : (
      <LoadError error={status.error} onRetry={() => void status.refetch()} />
    )
  }
  if (status.isPending) {
    return (
      <p className="text-sm text-muted-foreground" role="status">
        {t('connect.checking')}
      </p>
    )
  }
  const st = status.data
  if (!st.enabled || !st.available) return null
  const provider = st.provider_name ?? ''
  if (st.dns_ok && started) {
    return (
      <p className="text-sm text-tone-success" role="status">
        {t('connect.done')}
      </p>
    )
  }

  function run(confirm: boolean) {
    start.mutate(
      { domain, kind, confirm },
      {
        onSuccess: (out) => {
          if (out.needs_confirm) {
            setConflicts(out.conflicts ?? [])
            return
          }
          if (out.url) {
            setStarted(true)
            window.location.assign(out.url)
          }
        },
      },
    )
  }

  const providerError = st.last_result?.error
  return (
    <div className="space-y-2" aria-live="polite">
      {conflicts.length > 0 ? (
        <div className="space-y-1">
          <p className="text-sm font-medium">{t('connect.conflictTitle')}</p>
          {conflicts.map((c) => (
            <p key={`${c.type}-${c.value}`} className="font-mono text-sm">
              {c.type} {c.name} {c.value}
            </p>
          ))}
        </div>
      ) : null}
      <div className="flex flex-wrap items-center gap-2">
        <Button
          type="button"
          variant="outline"
          disabled={start.isPending || (started && !providerError)}
          onClick={() => {
            run(conflicts.length > 0)
          }}
        >
          <LinkGlassIcon className="size-4" aria-hidden="true" />
          {start.isPending
            ? t('connect.redirecting', { provider })
            : started && !providerError
              ? t('connect.waiting')
              : conflicts.length > 0
                ? t('connect.replace')
                : t('connect.button', { provider })}
        </Button>
      </div>
      {providerError ? (
        <p className="text-sm text-tone-danger" role="alert">
          {t('connect.providerError', { message: providerError })}
        </p>
      ) : null}
      {start.isError ? (
        <p className="text-sm text-tone-danger" role="alert">
          {start.error.message}
        </p>
      ) : null}
      <p className="text-xs text-muted-foreground">{t('connect.privacy')}</p>
    </div>
  )
}
