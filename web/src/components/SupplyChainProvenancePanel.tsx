import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { CheckGlassIcon, CopyGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { formatNumber } from '@/lib/formatDate'
import { useLatestBuildAttestation } from '../queries/buildAttestation'
import { useSbom, useSupplyChainSettings } from '../queries/supplyChain'
import type { AttestationVerification } from '../types/buildAttestation'
import { ClipReveal } from '@/components/ui/ClipReveal'

type ProvenanceT = (key: string, options?: Record<string, unknown>) => string

// The namespace stays out of the typed resources, which already sit at the compiler depth limit.
function useProvenanceT(): ProvenanceT {
  const { t } = useTranslation('supplyProvenance' as never)
  // eslint-disable-next-line @typescript-eslint/no-unnecessary-type-assertion
  return t as unknown as ProvenanceT
}

type AttestationState = 'verified' | 'unverified' | 'missing'

function stateOf(v: AttestationVerification | undefined): AttestationState {
  if (!v) return 'missing'
  return v.status === 'verified' && v.digest_match ? 'verified' : 'unverified'
}

const STATE_VARIANT = {
  verified: 'success',
  unverified: 'warning',
  missing: 'muted',
} as const

function CopyCommand({ command }: Readonly<{ command: string }>) {
  const t = useProvenanceT()
  const [copied, setCopied] = useState(false)
  const Icon = copied ? CheckGlassIcon : CopyGlassIcon
  return (
    <div className="flex items-center gap-1 rounded-md border border-border px-2 py-0.5">
      <code className="min-w-0 flex-1 truncate font-mono text-xs">
        <ClipReveal text={command} />
        {command}
      </code>
      <Button
        type="button"
        size="icon-sm"
        variant="ghost"
        aria-label={t('copyCommand')}
        title={copied ? t('copied') : t('copyCommand')}
        onClick={() => {
          void navigator.clipboard
            .writeText(command)
            .then(() => setCopied(true))
            .catch(() => undefined)
        }}
      >
        <Icon className="size-3.5" aria-hidden="true" />
      </Button>
    </div>
  )
}

// Provenance of the newest build: SBOM size, signed attestation and the policy that gates it.
export function SupplyChainProvenancePanel({
  appName,
}: Readonly<{ appName: string }>) {
  const t = useProvenanceT()
  const attestation = useLatestBuildAttestation(appName)
  const settings = useSupplyChainSettings(appName)
  const buildId = attestation.data?.build_id ?? ''
  const sbom = useSbom(appName, buildId, buildId !== '')
  const verification = attestation.data?.verification
  const state = attestation.isPending ? null : stateOf(verification)
  const source = settings.data?.policy_source
  const command = `levelrail-cli apps attestation ${appName} --build ${buildId || 'latest'} --verify`

  return (
    <section
      aria-label={t('title')}
      className="space-y-3 rounded-lg border border-border bg-card p-4"
    >
      <h3 className="text-sm font-medium">{t('title')}</h3>
      <dl className="grid gap-3 text-sm sm:grid-cols-3">
        <div className="space-y-1">
          <dt className="text-xs text-muted-foreground">{t('sbom.label')}</dt>
          <dd>
            {sbom.data
              ? t('sbom.value', {
                  formatted: formatNumber(sbom.data.package_count),
                })
              : t('sbom.none')}
          </dd>
        </div>
        <div className="space-y-1">
          <dt className="text-xs text-muted-foreground">
            {t('attestation.label')}
          </dt>
          <dd className="space-y-1">
            {state ? (
              <Badge variant={STATE_VARIANT[state]}>
                {t(`attestation.state.${state}`)}
              </Badge>
            ) : null}
            {state === 'unverified' && verification?.reason ? (
              <p className="text-xs text-muted-foreground">
                {verification.reason}
              </p>
            ) : null}
            {state === 'verified' && verification?.running ? (
              <p className="text-xs text-muted-foreground">
                {t('attestation.running')}
              </p>
            ) : null}
          </dd>
        </div>
        <div className="space-y-1">
          <dt className="text-xs text-muted-foreground">{t('policy.label')}</dt>
          <dd>
            {settings.data ? (
              <>
                {t(`policy.gate.${settings.data.scan_gate}`)}
                {source ? (
                  <span className="text-xs text-muted-foreground">
                    {' '}
                    ({t(`policy.source.${source}`)})
                  </span>
                ) : null}
              </>
            ) : (
              t('policy.unknown')
            )}
          </dd>
        </div>
      </dl>
      {state === 'verified' || state === 'unverified' ? (
        <div className="space-y-1">
          <p className="text-xs text-muted-foreground">{t('verifyHint')}</p>
          <CopyCommand command={command} />
        </div>
      ) : null}
    </section>
  )
}

// ref: 315c686509cd
