import { lazy, Suspense } from 'react'
import { CardSkeleton } from '@/components/ui/card-skeleton'
import type { TFunction } from 'i18next'
import { Trans, useTranslation } from 'react-i18next'
import { Link } from '@tanstack/react-router'
import { DownloadGlassIcon, ShieldCheckGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import { InfoTip, StatusPill, type Tone } from './kit'
import {
  useSbom,
  useScanDeployment,
  useSupplyChainSettings,
  useVulnerabilities,
} from '../queries/supplyChain'
import type {
  GateAction,
  SbomSummary,
  VulnCounts,
  VulnReport,
  VulnSeverity,
} from '../types/supplyChain'

const VulnFixButton = lazy(() => import('./security/VulnFixButton'))

const SEVERITIES: { key: VulnSeverity; tone: Tone }[] = [
  { key: 'critical', tone: 'danger' },
  { key: 'high', tone: 'danger' },
  { key: 'medium', tone: 'warning' },
  { key: 'low', tone: 'info' },
  { key: 'unknown', tone: 'neutral' },
]

const TOP_PACKAGES_SHOWN = 5
const TOP_LICENSES_SHOWN = 3

const GATE_TONE: Record<GateAction, Tone> = {
  allow: 'success',
  warn: 'warning',
  block: 'danger',
  override: 'warning',
}

export function VulnCountPills({ counts }: { counts: VulnCounts }) {
  const { t } = useTranslation('supplyChain')
  const shown = SEVERITIES.filter((s) => counts[s.key] > 0)
  if (shown.length === 0) {
    return <StatusPill tone="success" label={t('clean')} size="sm" />
  }
  return (
    <div className="flex flex-wrap gap-1.5">
      {shown.map((s) => (
        <StatusPill
          key={s.key}
          tone={s.tone}
          size="sm"
          label={t(`severity.${s.key}`, { count: counts[s.key] })}
        />
      ))}
    </div>
  )
}

function licenseSummary(
  sbom: SbomSummary,
  t: TFunction<'supplyChain'>,
): string {
  const top = sbom.licenses.slice(0, TOP_LICENSES_SHOWN)
  const parts = top.map((l) => `${l.license} ${l.count}`)
  if (sbom.unlicensed > 0) {
    parts.push(t('noLicense', { count: sbom.unlicensed }))
  }
  return parts.length > 0 ? parts.join(', ') : t('noLicenseData')
}

function ScanResult({ report }: { report: VulnReport }) {
  const { t } = useTranslation('supplyChain')
  const { scan, gate } = report
  if (scan.status === 'failed') {
    return (
      <p className="text-sm text-tone-danger">
        {t('scanFailed', { error: scan.error ?? t('unknownError') })}
      </p>
    )
  }
  if (!scan.counts) {
    return <p className="text-sm text-muted-foreground">{t('notScanned')}</p>
  }
  return (
    <div className="flex flex-col gap-2">
      <VulnCountPills counts={scan.counts} />
      {scan.top.length > 0 && (
        <ul className="flex flex-col gap-1 text-xs">
          {scan.top.slice(0, TOP_PACKAGES_SHOWN).map((v) => (
            <li key={`${v.id}-${v.package}`} className="break-words">
              <span className="font-mono">{v.id}</span> {v.package} {v.version}
              <span className="text-muted-foreground">
                {' '}
                {v.fixed_version
                  ? t('fixedIn', { version: v.fixed_version })
                  : t('noFix')}
              </span>
            </li>
          ))}
        </ul>
      )}
      {gate && gate.action !== 'allow' && (
        <div className="flex flex-wrap items-center gap-2">
          <StatusPill
            tone={GATE_TONE[gate.action]}
            size="sm"
            label={t(`gate.${gate.action}`)}
          />
          {gate.reason && (
            <span className="text-xs text-muted-foreground">{gate.reason}</span>
          )}
        </div>
      )}
    </div>
  )
}

export interface SupplyChainSectionProps {
  appName: string
  deploymentId: string
  /** From the deploy list: null or undefined means no SBOM was recorded. */
  sbomPackages: number | null | undefined
}

// SupplyChainSection shows the SBOM and vulnerability scan of one deploy
// (GET .../deployments/{id}/sbom and .../vulnerabilities) with a Scan now
// action. It only fetches when the deploy list says an SBOM exists.
export function SupplyChainSection({
  appName,
  deploymentId,
  sbomPackages,
}: Readonly<SupplyChainSectionProps>) {
  const { t } = useTranslation('supplyChain')
  const hasSbom = sbomPackages !== null && sbomPackages !== undefined
  const sbom = useSbom(appName, deploymentId, hasSbom)
  const vulns = useVulnerabilities(appName, deploymentId, hasSbom)
  const settings = useSupplyChainSettings(appName)
  const scan = useScanDeployment(appName, deploymentId)

  if (!hasSbom) {
    return (
      <p className="text-sm text-muted-foreground">
        <Trans
          t={t}
          i18nKey="noSbom"
          components={{ code: <code className="font-mono text-xs" /> }}
        />
      </p>
    )
  }
  if (sbom.isPending) {
    return <CardSkeleton titleWidth="w-40" rows={3} />
  }
  if (sbom.isError) {
    return <p className="text-sm text-muted-foreground">{t('loadError')}</p>
  }

  const data = sbom.data
  const canScan = settings.data?.scan_enabled === true
  const scanDisabledHint =
    settings.data?.server_enabled === false ? t('serverOff') : t('appOff')

  function scanNow() {
    scan.mutate(undefined, {
      onSuccess: () => toast.add({ title: t('scanFinished'), type: 'success' }),
      onError: (error) =>
        toast.add({
          title: t('scanFailedTitle'),
          description: error.message,
          type: 'error',
        }),
    })
  }

  return (
    <div className="flex flex-col gap-3">
      <dl className="flex flex-col gap-1 text-sm">
        <div className="flex items-baseline justify-between gap-4">
          <dt className="text-muted-foreground">{t('packages')}</dt>
          <dd>
            {data.package_count}
            <span className="ml-1 text-xs text-muted-foreground">
              {data.format === 'spdx' ? 'SPDX' : 'CycloneDX'}
              {data.provenance ? `, ${t('provenance')}` : ''}
            </span>
          </dd>
        </div>
        <div className="flex items-baseline justify-between gap-4">
          <dt className="shrink-0 text-muted-foreground">{t('licenses')}</dt>
          <dd className="min-w-0 text-right break-words">
            {licenseSummary(data, t)}
          </dd>
        </div>
      </dl>
      {data.top_packages.length > 0 && (
        <ul className="flex flex-col gap-0.5 font-mono text-xs">
          {data.top_packages.slice(0, TOP_PACKAGES_SHOWN).map((p) => (
            <li key={`${p.name}@${p.version ?? ''}`} className="break-words">
              {p.name}
              {p.version ? ` ${p.version}` : ''}
            </li>
          ))}
        </ul>
      )}
      {vulns.data ? <ScanResult report={vulns.data} /> : null}
      {vulns.data && (vulns.data.scan.fixable ?? 0) > 0 ? (
        <Suspense fallback={null}>
          <VulnFixButton appName={appName} deploymentId={deploymentId} />
        </Suspense>
      ) : null}
      <div className="flex flex-wrap items-center gap-2">
        <Button
          size="sm"
          variant="outline"
          onClick={scanNow}
          disabled={!canScan || scan.isPending}
        >
          <ShieldCheckGlassIcon
            className="size-5 text-tone-success"
            aria-hidden="true"
          />
          {scan.isPending ? t('scanning') : t('scanNow')}
        </Button>
        <InfoTip label={t('about')}>{t('aboutBody')}</InfoTip>
        {data.available && data.download_url && (
          <Button
            variant="ghost"
            size="sm"
            nativeButton={false}
            render={<a href={data.download_url} download />}
          >
            <DownloadGlassIcon className="size-5" aria-hidden="true" />
            SBOM
          </Button>
        )}
        {!canScan && (
          <span className="text-xs text-muted-foreground">
            {scanDisabledHint}{' '}
            <Link
              to="/apps/$name/deploy-settings"
              params={{ name: appName }}
              search={{ panel: 'supplyChain' }}
              className="underline underline-offset-4"
            >
              {t('deploySettings')}
            </Link>
          </span>
        )}
      </div>
    </div>
  )
}
