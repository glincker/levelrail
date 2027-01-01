// A proxy Levelrail writes for you: find it, review the diff, apply, verify.
// Apply stays bound to the exact inputs and domains the shown diff was made from.
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { LevelrailLoader } from '@/components/ui/levelrail-loader'
import { toast } from '@/components/ui/toast'
import { useIsRoot } from '@/hooks/useIsRoot'
import { useProxyProviderForm } from '../../hooks/useProxyProviderForm'
import { manualDefaults } from '../../lib/proxyManualFields'
import {
  verifyProxyRoutes,
  type DetectedProxy,
  type ProxyDomain,
} from '../../queries/proxyIntegration'
import { ChangeList } from './ChangeList'
import { dirError } from './flowModel'
import { FlowField, FlowShell } from './flowParts'
import type { FlowProps } from './flowTypes'
import { ProxyAsCode } from './ProxyAsCode'
import ProxyMissingState from './ProxyMissingState'
import { ProxyProviderResult } from './ProxyProviderResult'
import { ProxySetupConfirm } from './ProxySetupConfirm'
import { VerifyResults } from './VerifyResults'

const STEPS = ['detect', 'preview', 'apply', 'verify'] as const

function FoundFacts({ detected }: { detected: DetectedProxy }) {
  const { t } = useTranslation('domainProxy')
  const facts: [string, string][] = [
    ['container', detected.container],
    ['image', detected.image],
    ['ports', detected.published_ports.join(', ')],
    ['directory', detected.dynamic_dir],
    ['entrypointHttp', detected.entrypoint_http],
    ['entrypointHttps', detected.entrypoint_https],
    ['resolver', detected.cert_resolver],
    ['upstream', detected.upstream_host],
  ]
  return (
    <dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-4 gap-y-1 rounded-lg bg-muted p-3 text-xs">
      {facts
        .filter(([, value]) => value !== '')
        .map(([key, value]) => (
          <div key={key} className="col-span-2 grid grid-cols-subgrid">
            <dt className="text-muted-foreground">
              {t(`proxySetup.facts.${key}`)}
            </dt>
            <dd className="font-mono break-all">{value}</dd>
          </div>
        ))}
    </dl>
  )
}

export function ManagedFlow({
  open,
  kind,
  data,
  checking,
  refetch,
  restartPolling,
  onClose,
  onSwitchBack,
  onAddDomain,
}: FlowProps) {
  const { t } = useTranslation('proxyPage')
  const { t: tp } = useTranslation('domainProxy')
  const isRoot = useIsRoot()
  const form = useProxyProviderForm({ refetch, restartPolling })
  const [previewed, setPreviewed] = useState('')
  const [confirming, setConfirming] = useState(false)
  const [verified, setVerified] = useState<ProxyDomain[] | null>(null)
  const [verifying, setVerifying] = useState(false)
  const [redo, setRedo] = useState(false)
  const proxy = tp(`proxyPicker.provider.${kind}`)
  const shell = { open, kind, onClose, onChange: onClose }
  const switchBack =
    (data.provider ?? 'embedded') !== 'embedded' ? (
      <Button
        type="button"
        variant="outline"
        disabled={!isRoot || form.pending}
        onClick={onSwitchBack}
      >
        {t('inFront.switchBack')}
      </Button>
    ) : undefined

  if (data.domains.length === 0) {
    return (
      <FlowShell
        {...shell}
        secondary={switchBack}
        primary={{ label: t('actions.domain.title'), onClick: onAddDomain }}
      >
        <p className="text-sm">{t('flow.noDomain', { proxy })}</p>
      </FlowShell>
    )
  }

  const missing = data.detected.kind !== kind
  const showDir = !missing && !data.detected.dynamic_dir
  const showCert = !missing && kind === 'nginx' && !data.detected.cert_dir
  const dirValue = form.dir ?? manualDefaults(kind).dynamic_dir
  const directory = (showDir ? dirValue : (form.dir ?? '')).trim()
  const certDir = form.certDir.trim()
  const dirProblem = showDir ? dirError(dirValue) : null
  const certProblem = showCert && certDir !== '' ? dirError(certDir) : null
  const inputs = JSON.stringify([
    kind,
    directory,
    certDir,
    data.domains.map((d) => d.domain),
  ])
  // A reopened flow shows what is already applied, until asked to redo it.
  const restored =
    !missing &&
    form.result === null &&
    form.failure === null &&
    data.provider === kind &&
    data.settings.integration !== 'off'
  const applied = !redo && (restored || form.result?.dry_run === false)
  const reviewing =
    !applied &&
    form.result !== null &&
    form.failure === null &&
    previewed === inputs
  const stage = applied ? 'verify' : reviewing ? 'preview' : 'detect'
  // StepTrail counts from zero; verify is ticked only when every domain answers.
  const checked = data.domains.every(
    (d) => d.checked_at !== '' && !d.checked_at.startsWith('0001'),
  )
  // Stored check results only count for a reopened flow, never right after apply.
  const results =
    verified ?? (restored && !redo && checked ? data.domains : null)
  const allLive = results?.every((d) => d.reachable) ?? false
  const reached = results
    ? STEPS.indexOf('verify') + (allLive ? 1 : 0)
    : STEPS.indexOf(confirming ? 'apply' : stage)
  const root = isRoot ? undefined : tp('proxyPicker.rootOnly')
  const invalid = dirProblem ?? certProblem

  const preview = () => {
    setVerified(null)
    setPreviewed(inputs)
    form.run(false, kind, directory || undefined)
  }
  const apply = () => {
    setConfirming(false)
    setPreviewed('')
    setRedo(false)
    form.run(true, kind, directory || undefined)
  }
  const verify = async () => {
    setVerifying(true)
    try {
      setVerified((await verifyProxyRoutes()).domains)
    } catch (error) {
      toast.add({
        title: t('software.verifyFailed'),
        description: error instanceof Error ? error.message : undefined,
        type: 'error',
      })
    } finally {
      setVerifying(false)
    }
  }

  return (
    <FlowShell
      {...shell}
      steps={STEPS.map((s) => t(`inFront.step.${s}`))}
      current={reached}
      secondary={switchBack}
      status={
        (data.provider ?? 'embedded') === kind
          ? t('inFront.inUse', { proxy })
          : undefined
      }
      onBack={
        stage === 'preview'
          ? () => setPreviewed('')
          : stage === 'verify' && !missing
            ? () => {
                setRedo(true)
                setVerified(null)
              }
            : undefined
      }
      primary={
        missing
          ? {
              label: tp('proxyPicker.recheck'),
              busy: checking,
              onClick: form.recheck,
            }
          : stage === 'detect'
            ? {
                label: t('software.preview'),
                busy: form.pending,
                disabledReason:
                  root ?? (invalid ? t(`flow.errors.${invalid}`) : undefined),
                onClick: preview,
              }
            : stage === 'verify'
              ? {
                  label: results ? t('flow.again') : t('software.verify'),
                  busy: verifying,
                  disabledReason: root,
                  onClick: () => void verify(),
                }
              : undefined
      }
      commit={
        !missing && stage !== 'verify'
          ? {
              label: tp('proxyPicker.apply'),
              busy: stage === 'preview' && form.pending,
              disabledReason:
                stage === 'preview' ? root : t('flow.managed.reviewFirst'),
              onClick: () => setConfirming(true),
            }
          : undefined
      }
    >
      {missing ? (
        <ProxyMissingState
          kind={kind}
          proxyName={proxy}
          data={data}
          canChange={isRoot}
          busy={form.pending}
          checking={checking}
          onBackToBuiltIn={onSwitchBack}
          onInstalled={(plan) => {
            form.setDir(plan.route_dir)
            form.recheck()
          }}
          onSaveManual={form.saveManual}
          onRecheck={form.recheck}
        />
      ) : null}
      {!missing && stage === 'detect' ? (
        <>
          <p className="text-sm">{t('flow.managed.found', { proxy })}</p>
          <FoundFacts detected={data.detected} />
          {showDir ? (
            <FlowField
              label={tp('proxyPicker.inputs.dir')}
              hint={tp('proxyPicker.inputs.dirHint')}
              value={dirValue}
              error={dirProblem}
              onChange={form.setDir}
            />
          ) : null}
          {showCert ? (
            <FlowField
              label={tp('proxyPicker.inputs.certDir')}
              hint={tp('proxyPicker.inputs.certDirHint')}
              value={form.certDir}
              error={certProblem}
              onChange={form.setCertDir}
            />
          ) : null}
        </>
      ) : null}
      {form.pending ? <LevelrailLoader size="row" /> : null}
      {form.failure ? (
        <ProxyProviderResult result={null} failure={form.failure} />
      ) : null}
      {stage === 'preview' ? (
        <ChangeList changes={form.result?.changes ?? []} />
      ) : null}
      {stage === 'verify' ? (
        <>
          <p role="status" className="text-sm">
            {tp('proxyPicker.applyDone')}
          </p>
          {results ? <VerifyResults domains={results} managed /> : null}
          <ProxyAsCode data={data} />
        </>
      ) : null}
      <ProxySetupConfirm
        open={confirming}
        onOpenChange={setConfirming}
        directory={directory || data.detected.dynamic_dir}
        domains={data.domains.map((d) => d.domain)}
        pending={form.pending}
        onConfirm={apply}
      />
    </FlowShell>
  )
}

// ref: 7739f9b9047a
