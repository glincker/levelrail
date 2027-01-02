// Back to the built-in ingress: what stops, with the old values, and one button.
import { useTranslation } from 'react-i18next'
import { useIsRoot } from '@/hooks/useIsRoot'
import { useProxyProviderForm } from '../../hooks/useProxyProviderForm'
import { ProxyConfigCard } from '../network/ProxyConfigCard'
import { FlowShell } from './flowParts'
import type { FlowProps } from './flowTypes'
import { ProxyAsCode } from './ProxyAsCode'

export function BuiltInFlow({
  open,
  data,
  refetch,
  restartPolling,
  onClose,
}: FlowProps) {
  const { t } = useTranslation('proxyPage')
  const { t: tp } = useTranslation('domainProxy')
  const isRoot = useIsRoot()
  const form = useProxyProviderForm({ refetch, restartPolling })
  const current = data.provider ?? 'embedded'
  const inUse = current === 'embedded'

  return (
    <FlowShell
      open={open}
      kind="embedded"
      onClose={onClose}
      onChange={onClose}
      primary={
        inUse
          ? { label: t('close'), onClick: onClose }
          : {
              label: tp('proxyPicker.useEmbedded'),
              busy: form.pending,
              disabledReason: isRoot ? undefined : tp('proxyPicker.rootOnly'),
              onClick: () => form.switchToEmbedded(data.settings),
            }
      }
    >
      {inUse ? (
        <>
          <p role="status" className="text-sm">
            {t('flow.builtin.already')}
          </p>
          <details className="rounded-lg ring-1 ring-border">
            <summary className="cursor-pointer rounded-lg px-3 py-2 text-sm font-medium outline-none focus-visible:ring-2 focus-visible:ring-ring">
              {t('flow.builtin.advanced')}
            </summary>
            <div className="p-3">
              <ProxyConfigCard />
            </div>
          </details>
        </>
      ) : (
        <>
          <p className="text-sm">{t('software.builtinText')}</p>
          <dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-3 gap-y-1 rounded-lg bg-muted p-3 text-xs">
            <dt className="font-medium">{t('software.old.provider')}</dt>
            <dd className="font-mono">
              {tp(`proxyPicker.provider.${current}`)}
            </dd>
            <dt className="font-medium">{t('software.old.directory')}</dt>
            <dd className="font-mono break-all">
              {data.settings.dynamic_dir || '-'}
            </dd>
            <dt className="font-medium">{t('stats.domains')}</dt>
            <dd className="font-mono break-all">
              {data.domains.map((d) => d.domain).join(', ') || '-'}
            </dd>
          </dl>
        </>
      )}
      {data.domains.length > 0 ? <ProxyAsCode data={data} /> : null}
    </FlowShell>
  )
}

// ref: 6a3ab04d4121
