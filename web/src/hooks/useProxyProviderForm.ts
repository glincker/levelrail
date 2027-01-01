import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from '@/components/ui/toast'
import type { ProxyFailure } from '../components/proxy/ProxyProviderResult'
import { ApiError } from '../lib/apiError'
import {
  useSetupProxyIntegration,
  useUpdateProxySettings,
  type ProxyIntegration,
  type ProxyProviderKind,
  type ProxySettings,
  type ProxySetupResult,
} from '../queries/proxyIntegration'

// The saved provider wins; while none is saved, the detected proxy is the
// useful starting point.
function defaultChoice(data: ProxyIntegration): ProxyProviderKind {
  if (data.provider && data.provider !== 'embedded') return data.provider
  const found = (data.providers ?? []).find((p) => p.detected)
  return found?.kind ?? 'embedded'
}

// Form state and result handling for the proxy provider card.
export function useProxyProviderForm({
  refetch,
  restartPolling,
}: {
  refetch: () => unknown
  restartPolling: () => void
}) {
  const { t } = useTranslation('domainProxy')
  const setup = useSetupProxyIntegration()
  const update = useUpdateProxySettings()
  const [choice, setChoice] = useState<ProxyProviderKind | null>(null)
  const [dir, setDir] = useState<string | null>(null)
  const [certDir, setCertDir] = useState('')
  const [result, setResult] = useState<ProxySetupResult | null>(null)
  const [failure, setFailure] = useState<ProxyFailure | null>(null)

  const recheck = () => {
    restartPolling()
    void refetch()
  }

  const choose = (kind: ProxyProviderKind) => {
    setChoice(kind)
    setResult(null)
    setFailure(null)
  }

  const run = (
    confirm: boolean,
    provider: ProxyProviderKind,
    dynamicDir: string | undefined,
  ) => {
    setup.mutate(
      {
        confirm,
        provider,
        dynamic_dir: dynamicDir,
        cert_dir: certDir.trim() || undefined,
      },
      {
        onSuccess: (res) => {
          setResult(res)
          setFailure(null)
          if (confirm && !res.manual) {
            restartPolling()
            toast.add({ title: t('proxyPicker.applyDone'), type: 'success' })
          }
        },
        onError: (error) => {
          setResult(null)
          setFailure({
            message: error.message,
            status: error instanceof ApiError ? error.status : 0,
            applying: confirm,
          })
          toast.add({
            title: confirm
              ? t('proxyPicker.applyFailed')
              : t('proxyPicker.dryRunFailed'),
            type: 'error',
          })
        },
      },
    )
  }

  const save = (
    settings: ProxySettings,
    done: () => void,
    doneTitle: string,
    failedTitle: string,
  ) => {
    update.mutate(settings, {
      onSuccess: () => {
        done()
        toast.add({ title: doneTitle, type: 'success' })
      },
      onError: (error) => {
        toast.add({
          title: failedTitle,
          description: error.message,
          type: 'error',
        })
      },
    })
  }

  return {
    setup,
    pending: setup.isPending || update.isPending,
    dir,
    setDir,
    certDir,
    setCertDir,
    result,
    failure,
    selectedFor: (data: ProxyIntegration) => choice ?? defaultChoice(data),
    choose,
    run,
    recheck,
    switchToEmbedded: (settings: ProxySettings) =>
      save(
        { ...settings, integration: 'off' },
        () => {
          setChoice('embedded')
          restartPolling()
        },
        t('proxyPicker.embeddedDone'),
        t('proxyPicker.embeddedFailed'),
      ),
    saveManual: (settings: ProxySettings) =>
      save(
        settings,
        recheck,
        t('proxyMissing.manual.saved'),
        t('proxyMissing.manual.saveFailed'),
      ),
  }
}

// ref: e97637d54eaf
