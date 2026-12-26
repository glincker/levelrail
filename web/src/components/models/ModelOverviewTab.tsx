import { useTranslation } from 'react-i18next'
import { copyText } from '@/lib/clipboard'
import { CopyGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { RelativeTime } from '@/components/kit'
import { gpuSummary, nodeLabel } from '../../lib/models'
import { chatCurlExample } from '../../lib/modelPresentation'
import type { ModelResource } from '../../types/models'
import { ModelEndpointPanel } from './ModelEndpointPanel'
import { ModelEnginePanel } from './ModelEnginePanel'
import { ModelCpuPanel } from './ModelCpuPanel'
import { ModelFitCard } from './ModelFitCard'
import { ModelResidencyCard } from './ModelResidencyCard'
import { ReplaceHfTokenDialog } from './ReplaceHfTokenDialog'
import { TruncatedText } from '@/components/ui/TruncatedText'

function Fact({ label, value }: { label: string; value: string }) {
  return (
    <div className="rounded-md border border-border p-3">
      <dt className="text-xs text-muted-foreground">{label}</dt>
      <TruncatedText
        as="dd"
        text={value}
        className="mt-0.5 truncate font-mono text-sm text-foreground"
      />
    </div>
  )
}

function CopyButton({
  value,
  label,
  copied,
}: {
  value: string
  label: string
  copied: string
}) {
  const { t } = useTranslation('models')
  return (
    <Button
      type="button"
      variant="outline"
      size="sm"
      aria-label={label}
      onClick={() => {
        void copyText(value, undefined, { title: copied })
      }}
    >
      <CopyGlassIcon size="1.4em" aria-hidden="true" />
      {t('overview.copy')}
    </Button>
  )
}

export function ModelOverviewTab({ model }: { model: ModelResource }) {
  const { t } = useTranslation('models')
  const url = model.endpoint_url
  const curl = url
    ? chatCurlExample(url, model.external?.models[0] ?? model.model)
    : ''
  return (
    <div className="space-y-6">
      {model.status.message ? (
        <p className="text-sm text-muted-foreground">{model.status.message}</p>
      ) : null}
      {model.engine === 'external' ? (
        <ModelEndpointPanel model={model} />
      ) : (
        <>
          <dl className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
            <Fact label={t('overview.engine')} value={model.engine} />
            <Fact label={t('overview.model')} value={model.model} />
            <Fact label={t('overview.node')} value={nodeLabel(model.node_id)} />
            <Fact
              label={
                model.compute === 'cpu'
                  ? t('overview.compute')
                  : t('overview.gpu')
              }
              value={gpuSummary(model)}
            />
            <Fact
              label={t('overview.contextLength')}
              value={
                model.context_length
                  ? String(model.context_length)
                  : t('overview.engineDefault')
              }
            />
            <Fact
              label={t('overview.quantization')}
              value={model.quantization || t('overview.fromModel')}
            />
          </dl>
          {model.hf_token_set ? (
            <ReplaceHfTokenDialog modelName={model.name} />
          ) : null}
          <ModelResidencyCard
            key={`${model.residency}-${String(model.idle_ttl_seconds)}`}
            model={model}
          />
          {model.compute === 'cpu' ? (
            <ModelCpuPanel model={model} />
          ) : (
            <ModelFitCard modelName={model.name} />
          )}
          <ModelEnginePanel modelName={model.name} engine={model.engine} />
        </>
      )}
      <section aria-label={t('overview.endpoint')} className="space-y-2">
        <h3 className="text-sm font-semibold">{t('overview.endpoint')}</h3>
        {url ? (
          <>
            <div className="flex items-center gap-2">
              <TruncatedText
                as="code"
                text={url}
                className="min-w-0 flex-1 truncate rounded-md border border-border bg-muted px-3 py-2 font-mono text-xs"
              />
              <CopyButton
                value={url}
                label={t('overview.copyEndpoint')}
                copied={t('overview.endpointCopied')}
              />
            </div>
            <div className="flex items-start gap-2">
              <pre className="min-w-0 flex-1 overflow-x-auto rounded-md border border-border bg-muted p-3 font-mono text-xs">
                {curl}
              </pre>
              <CopyButton
                value={curl}
                label={t('overview.copyCurl')}
                copied={t('overview.curlCopied')}
              />
            </div>
            <p className="text-xs text-muted-foreground">
              {t('overview.apiKeyHint')}
            </p>
          </>
        ) : (
          <p className="text-sm text-muted-foreground">
            {t('overview.pending')}
          </p>
        )}
      </section>
      <p className="text-xs text-muted-foreground">
        {t('overview.deployed')} <RelativeTime at={model.created_at} />
      </p>
    </div>
  )
}
