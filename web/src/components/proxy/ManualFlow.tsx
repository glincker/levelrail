// A proxy you run yourself: say where it is, copy the config, check it answers.
import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { CodeBlock } from '@/components/ui/code-block'
import { Label } from '@/components/ui/label'
import { LevelrailLoader } from '@/components/ui/levelrail-loader'
import { RadioGroup, RadioGroupItem } from '@/components/ui/radio-group'
import { toast } from '@/components/ui/toast'
import { useIsRoot } from '@/hooks/useIsRoot'
import { useProxyProviderForm } from '../../hooks/useProxyProviderForm'
import {
  verifyProxyRoutes,
  type ProxyDomain,
} from '../../queries/proxyIntegration'
import { hostError, MANUAL_FILES, withUpstream } from './flowModel'
import { FlowField, FlowShell } from './flowParts'
import type { FlowProps } from './flowTypes'
import { ProxyProviderResult } from './ProxyProviderResult'
import { VerifyResults } from './VerifyResults'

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
  const [verified, setVerified] = useState<ProxyDomain[] | null>(null)
  const [verifying, setVerifying] = useState(false)
  const id = useId()
  const proxy = tp(`proxyPicker.provider.${kind}`)
  const files = kind === 'haproxy' ? MANUAL_FILES.haproxy : MANUAL_FILES.caddy
  const addressError = place === 'other' ? hostError(address) : null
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
  const verify = async () => {
    setStep('verify')
    setVerifying(true)
    try {
      setVerified((await verifyProxyRoutes()).domains)
    } catch (error) {
      setVerified(null)
      toast.add({
        title: t('software.verifyFailed'),
        description: error instanceof Error ? error.message : undefined,
        type: 'error',
      })
    } finally {
      setVerifying(false)
    }
  }
  const raw = form.result?.snippet ?? ''
  const snippet =
    place === 'other'
      ? withUpstream(
          raw,
          data.detected.upstream_host || data.settings.upstream_host,
          address,
        )
      : raw
  const root = isRoot ? undefined : tp('proxyPicker.rootOnly')

  return (
    <FlowShell
      {...shell}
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
                  onClick: () => void verify(),
                }
            : {
                label: t('flow.again'),
                busy: verifying,
                disabledReason: root,
                onClick: () => void verify(),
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
          {verifying ? <LevelrailLoader size="row" /> : null}
          {!verifying && verified ? <VerifyResults domains={verified} /> : null}
          {!verifying && !verified ? (
            <p role="alert" className="text-sm">
              {t('software.verifyFailed')}
            </p>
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
