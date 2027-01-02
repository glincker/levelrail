// A proxy you run yourself: say where it is, copy the config, check it answers.
import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { CodeBlock } from '@/components/ui/code-block'
import { Label } from '@/components/ui/label'
import { LevelrailLoader } from '@/components/ui/levelrail-loader'
import { RadioGroup, RadioGroupItem } from '@/components/ui/radio-group'
import { useIsRoot } from '@/hooks/useIsRoot'
import { useProxyProviderForm } from '../../hooks/useProxyProviderForm'
import { useCheckProxy, useTrustProxyTLS } from '../../queries/proxyIntegration'
import {
  hostError,
  MANUAL_FILES,
  proxyAddressError,
  withUpstream,
} from './flowModel'
import { FlowField, FlowShell } from './flowParts'
import type { FlowProps } from './flowTypes'
import { ProxyProviderResult } from './ProxyProviderResult'

const PLACES = ['this', 'other', 'unsure'] as const
type Place = (typeof PLACES)[number]
type Step = 'where' | 'config' | 'verify'
const STEPS: Step[] = ['where', 'config', 'verify']

export function ManualFlow({
  open,
  kind,
  data,
  refetch,
  restartPolling,
  onClose,
  onAddDomain,
}: FlowProps) {
  const { t } = useTranslation('proxyPage')
  const { t: tp } = useTranslation('domainProxy')
  const isRoot = useIsRoot()
  const form = useProxyProviderForm({ refetch, restartPolling })
  const [step, setStep] = useState<Step>('where')
  const [place, setPlace] = useState<Place>('this')
  const [address, setAddress] = useState('')
  const [typedProxy, setTypedProxy] = useState<string | null>(null)
  const check = useCheckProxy()
  const trust = useTrustProxyTLS()
  const id = useId()
  const proxy = tp(`proxyPicker.provider.${kind}`)
  const files = kind === 'haproxy' ? MANUAL_FILES.haproxy : MANUAL_FILES.caddy
  const addressError = place === 'other' ? hostError(address) : null
  const saved = data.in_use?.provider === kind ? data.in_use : undefined
  const proxyAddress =
    typedProxy ?? saved?.address ?? (place === 'other' ? '' : '127.0.0.1')
  const proxyError = proxyAddressError(proxyAddress)
  const shell = { open, kind, onClose, onChange: onClose }

  if (data.domains.length === 0) {
    return (
      <FlowShell
        {...shell}
        primary={{ label: t('actions.domain.title'), onClick: onAddDomain }}
      >
        <p className="text-sm">{t('flow.noDomain', { proxy })}</p>
      </FlowShell>
    )
  }

  const generate = () => {
    setStep('config')
    form.run(false, kind, undefined)
  }
  const verify = () => {
    setStep('verify')
    if (isRoot && proxyError === null) {
      check.mutate({ provider: kind, address: proxyAddress.trim() })
    }
  }
  const raw = form.result?.snippet ?? ''
  const snippet =
    place === 'other'
      ? withUpstream(
          raw,
          data.settings.upstream_host || data.detected.upstream_host,
          address,
        )
      : raw
  const root = isRoot ? undefined : tp('proxyPicker.rootOnly')

  return (
    <FlowShell
      {...shell}
      status={saved ? t('inFront.inUse', { proxy }) : undefined}
      steps={STEPS.map((s) => t(`flow.manual.step.${s}`))}
      current={STEPS.indexOf(step)}
      onBack={
        step === 'where'
          ? undefined
          : () => setStep(step === 'verify' ? 'config' : 'where')
      }
      primary={
        step === 'where'
          ? {
              label: t('flow.manual.show'),
              disabledReason:
                root ??
                (addressError ? t(`flow.errors.${addressError}`) : undefined),
              onClick: generate,
            }
          : step === 'config'
            ? form.failure
              ? { label: t('retry'), onClick: generate, busy: form.pending }
              : {
                  label: t('flow.manual.check'),
                  busy: form.pending,
                  disabledReason: snippet
                    ? undefined
                    : t('flow.manual.waiting'),
                  onClick: verify,
                }
            : {
                label: t('flow.manual.checkThrough', { proxy }),
                busy: check.isPending,
                disabledReason:
                  root ??
                  (proxyError ? t(`flow.errors.${proxyError}`) : undefined),
                onClick: verify,
              }
      }
    >
      {step === 'where' ? (
        <>
          <p id={id} className="text-sm font-medium">
            {t('flow.manual.where', { proxy })}
          </p>
          <RadioGroup
            aria-labelledby={id}
            value={place}
            onValueChange={(v) => setPlace(v as Place)}
          >
            {PLACES.map((p) => (
              <Label key={p} className="flex items-center gap-2 font-normal">
                <RadioGroupItem value={p} />
                {t(`flow.manual.place.${p}`)}
              </Label>
            ))}
          </RadioGroup>
          {place === 'other' ? (
            <FlowField
              label={t('flow.manual.address')}
              hint={t('flow.manual.addressHint')}
              value={address}
              error={address === '' ? null : addressError}
              onChange={setAddress}
            />
          ) : null}
        </>
      ) : null}
      {step === 'config' ? (
        <>
          {form.pending ? <LevelrailLoader size="row" /> : null}
          {form.failure?.message.includes('upstream_unreachable') ? (
            <div role="alert" className="space-y-2 text-sm">
              <p className="font-medium">{t('flow.manual.noUpstream.title')}</p>
              <p>{t('flow.manual.noUpstream.body', { proxy })}</p>
              <p className="font-mono text-xs break-words text-muted-foreground">
                {form.failure.message}
              </p>
            </div>
          ) : form.failure ? (
            <ProxyProviderResult result={null} failure={form.failure} />
          ) : null}
          {snippet ? (
            <>
              <CodeBlock code={snippet} label={t('flow.manual.configLabel')} />
              <p className="text-sm">{t('flow.manual.file', { proxy })}</p>
              <CodeBlock code={files.path} label={t('flow.manual.pathLabel')} />
              <p className="text-sm">{t('flow.manual.reload')}</p>
              <CodeBlock
                code={files.reload}
                label={t('flow.manual.reloadLabel')}
              />
              <p className="text-xs text-muted-foreground">
                {t('flow.manual.usual')}
              </p>
            </>
          ) : form.result ? (
            <p role="status" className="text-sm">
              {t('flow.manual.empty')}
            </p>
          ) : null}
        </>
      ) : null}
      {step === 'verify' ? (
        <>
          <FlowField
            label={t('flow.manual.proxyAddress', { proxy })}
            hint={t('flow.manual.proxyAddressHint')}
            value={proxyAddress}
            error={proxyAddress === '' ? null : proxyError}
            onChange={(v) => {
              setTypedProxy(v)
              check.reset()
            }}
          />
          {check.isPending ? <LevelrailLoader size="row" /> : null}
          {check.data?.ok ? (
            <div role="status" className="space-y-1 text-sm">
              <p className="font-medium">{t('flow.manual.passed')}</p>
              <p>{check.data.message}</p>
              {check.data.warning ? <p>{check.data.warning}</p> : null}
            </div>
          ) : check.data || check.error ? (
            <div role="alert" className="space-y-1 text-sm">
              <p className="font-medium">{t('flow.manual.failed')}</p>
              <p>{check.data?.message ?? check.error?.message}</p>
              {check.data?.code === 'redirect_loop' ? (
                <>
                  <p>{t('flow.manual.trustProxy.change')}</p>
                  {trust.error ? <p>{trust.error.message}</p> : null}
                  <Button
                    size="sm"
                    disabled={trust.isPending}
                    onClick={() =>
                      trust.mutate(undefined, { onSuccess: verify })
                    }
                  >
                    {t('flow.manual.trustProxy.button')}
                  </Button>
                </>
              ) : null}
            </div>
          ) : null}
          <p className="text-xs text-muted-foreground">
            {t('flow.manual.limit', { proxy })}
          </p>
        </>
      ) : null}
    </FlowShell>
  )
}

// ref: 073eab7b31f2
