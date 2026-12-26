import {
  SelectedMark,
  selectableCardClass,
} from '@/components/ui/selectable-card'
import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'
import { useDebouncedValue } from '../hooks/useDebouncedValue'
import {
  diskTone,
  fitTone,
  formatBytes,
  parseHfRef,
  statusTone,
  tokenFingerprint,
  withQuant,
  type HfRef,
} from '../lib/modelPreflight'
import { LOCAL_NODE } from '../lib/modelDeployForm'
import { usePreflight } from '../queries/modelPreflight'
import type { ModelEngine } from '../types/models'
import type {
  PreflightQuant,
  PreflightRequest,
  PreflightResult,
} from '../types/modelPreflight'
import { InfoTip, SkeletonLine, StatusPill } from './kit'

const DEBOUNCE_MS = 500

export interface ModelPreflightPanelProps {
  engine: ModelEngine
  model: string
  node: string
  hfToken: string
  gpus?: string
  onPickModel: (model: string) => void
}

// Live Hugging Face check under the model field: existence, gated access,
// size, quantizations with a fit estimate, and free disk on the node.
export function ModelPreflightPanel({
  engine,
  model,
  node,
  hfToken,
  gpus = 'all',
  onPickModel,
}: ModelPreflightPanelProps) {
  const { t } = useTranslation('models')
  const debouncedModel = useDebouncedValue(model, DEBOUNCE_MS)
  const debouncedToken = useDebouncedValue(hfToken.trim(), DEBOUNCE_MS)
  const ref = useMemo(
    () => parseHfRef(engine, debouncedModel),
    [engine, debouncedModel],
  )
  const req = useMemo<PreflightRequest | null>(() => {
    if (!ref) return null
    return {
      repo: ref.repo,
      engine,
      quant: ref.quant || undefined,
      gpu_count: /^[1-9]\d*$/.test(gpus.trim()) ? Number(gpus) : undefined,
      node_id: node === LOCAL_NODE ? undefined : node,
      hf_token: debouncedToken || undefined,
    }
  }, [ref, engine, node, gpus, debouncedToken])
  const query = usePreflight(req, tokenFingerprint(debouncedToken))

  if (!ref) return null
  const settling = model !== debouncedModel || query.isFetching
  return (
    <section
      aria-label={t('preflight.label')}
      aria-busy={settling}
      className="space-y-2 rounded-lg border border-border bg-muted/30 p-3 text-xs"
    >
      {query.isPending ? (
        <div className="space-y-1.5" role="status">
          <span className="sr-only">{t('preflight.checking')}</span>
          <SkeletonLine width="66%" />
          <SkeletonLine width="50%" />
        </div>
      ) : query.isError ? (
        <p role="alert" className="text-destructive">
          {t('preflight.failed', { error: query.error.message })}
        </p>
      ) : (
        <PreflightBody
          result={query.data}
          engine={engine}
          hfRef={ref}
          stale={settling}
          onPickModel={onPickModel}
        />
      )}
    </section>
  )
}

function PreflightBody({
  result,
  engine,
  hfRef,
  stale,
  onPickModel,
}: {
  result: PreflightResult
  engine: ModelEngine
  hfRef: HfRef
  stale: boolean
  onPickModel: (model: string) => void
}) {
  const { t } = useTranslation('models')
  const known = result.exists
  return (
    <div className={stale ? 'space-y-2 opacity-70' : 'space-y-2'}>
      <div className="flex flex-wrap items-center gap-2">
        <StatusPill
          tone={statusTone(result.status)}
          label={t(`preflight.status.${result.status}`)}
          size="sm"
        />
        {result.gated ? (
          <span className="inline-flex items-center gap-1 text-muted-foreground">
            {t('preflight.gated')}
            <InfoTip label={t('preflight.gatedAbout')}>
              {t('preflight.gatedHelp')}
            </InfoTip>
          </span>
        ) : null}
        {known && result.license ? (
          <span className="text-muted-foreground">
            {t('preflight.license', { license: result.license })}
          </span>
        ) : null}
        {known ? (
          <span className="text-muted-foreground">
            {t('preflight.size', {
              size: formatBytes(result.total_bytes),
              count: result.file_count,
            })}
          </span>
        ) : null}
      </div>

      <p role="status" className="text-foreground">
        {result.message}
        {result.retry_after_seconds
          ? ` ${t('preflight.retryIn', { seconds: result.retry_after_seconds })}`
          : ''}
      </p>
      {result.next_step ? (
        <p className="text-muted-foreground">
          {t('preflight.next', { step: result.next_step })}
        </p>
      ) : null}

      {known ? (
        <>
          {result.quants.length > 0 && engine !== 'vllm' ? (
            <QuantPicker
              quants={result.quants}
              selected={hfRef.quant}
              onPick={(q) => {
                onPickModel(withQuant(hfRef, q))
              }}
            />
          ) : null}
          {result.selected ? (
            <p className="flex flex-wrap items-center gap-2 text-muted-foreground">
              <span>
                {t(
                  hfRef.quant || result.quants.length === 0 || engine === 'vllm'
                    ? 'preflight.willDownload'
                    : 'preflight.recommendedNotSelected',
                  {
                    label: result.selected.label,
                    size: formatBytes(result.selected.bytes),
                  },
                )}
              </span>
              {result.selected.fit !== 'unknown' ? (
                <StatusPill
                  tone={fitTone(result.selected.fit)}
                  label={t(`preflight.fit.${result.selected.fit}`)}
                  size="sm"
                  title={t('preflight.fitTitle')}
                />
              ) : null}
            </p>
          ) : null}
          <p className="text-muted-foreground">{result.engine_hint}</p>
          <DiskLine result={result} />
          {result.recommendation_note ? (
            <p className="text-muted-foreground">
              {result.recommendation_note}
            </p>
          ) : null}
          {result.warnings.map((w) => (
            <p key={w} className="text-warning">
              {w}
            </p>
          ))}
          <p className="text-muted-foreground/80">{result.estimate_note}</p>
        </>
      ) : null}
    </div>
  )
}

function QuantPicker({
  quants,
  selected,
  onPick,
}: {
  quants: PreflightQuant[]
  selected: string
  onPick: (quant: string) => void
}) {
  const { t } = useTranslation('models')
  return (
    <div className="space-y-1.5">
      <p className="flex items-center gap-1 font-medium text-foreground">
        {t('preflight.quant')}
        <InfoTip label={t('preflight.quantAbout')}>
          {t('preflight.quantHelp')}
        </InfoTip>
      </p>
      <ul className="grid gap-1">
        {quants.map((q) => {
          const active = selected.toLowerCase() === q.name.toLowerCase()
          return (
            <li key={q.name}>
              <button
                type="button"
                aria-pressed={active}
                onClick={() => {
                  onPick(q.name)
                }}
                className={selectableCardClass(
                  active,
                  'flex w-full items-center gap-2 rounded-md px-2 py-1 pr-7 text-left',
                )}
              >
                <SelectedMark selected={active} />
                <span className="font-mono text-foreground">{q.name}</span>
                <span className="text-muted-foreground">
                  {formatBytes(q.bytes)}
                </span>
                {q.recommended ? (
                  <span className="text-primary">
                    {t('preflight.recommended')}
                  </span>
                ) : null}
                {q.fit !== 'unknown' ? (
                  <span className="ml-auto">
                    <StatusPill
                      tone={fitTone(q.fit)}
                      label={t(`preflight.fit.${q.fit}`)}
                      size="sm"
                      title={t('preflight.fitTitle')}
                    />
                  </span>
                ) : null}
              </button>
            </li>
          )
        })}
      </ul>
    </div>
  )
}

function DiskLine({ result }: { result: PreflightResult }) {
  const { t } = useTranslation('models')
  const { disk } = result
  return (
    <p className="flex flex-wrap items-center gap-2 text-muted-foreground">
      {disk.status !== 'unknown' ? (
        <StatusPill
          tone={diskTone(disk.status)}
          label={t(`preflight.disk.${disk.status}`)}
          size="sm"
        />
      ) : null}
      <span>
        {disk.message}
        {disk.free_bytes !== null && disk.required_bytes > 0
          ? ` ${t('preflight.diskNeeds', {
              required: formatBytes(disk.required_bytes),
              free: formatBytes(disk.free_bytes),
            })}`
          : ''}
      </span>
    </p>
  )
}
