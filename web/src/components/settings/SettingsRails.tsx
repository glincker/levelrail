import { Link } from '@tanstack/react-router'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  PageRail,
  PageRailRow,
  PageRailSection,
} from '@/components/shell/PageRail'
import { Badge } from '@/components/ui/badge'
import {
  TelemetryGauge,
  TelemetryLink,
  TelemetryPanel,
  TelemetryRow,
  TelemetrySection,
} from '@/components/ui/TelemetryPanel'
import { formatBytes } from '@/lib/format'
import { diskState } from '@/lib/diskLevels'
import { certificatesQueryOptions } from '../../queries/certificates'
import { HelpLink } from '../HelpLink'
import { formatAbsolute } from '../../lib/dateFormat'
import { usePasskeys } from '../../queries/passkeys'
import { useSession } from '../../queries/security'
import { useTwoFactorStatus } from '../../queries/twoFactor'
import { useSystemStatus } from '../../queries/systemStatus'
import { updatesQueryOptions } from '../../queries/updates'
import type { BackupTarget } from '../../types/backupTarget'

const linkClass =
  'text-sm font-medium text-foreground underline underline-offset-4 hover:no-underline'

/** SecurityRail summarises sign-in protection with jumps to the cards on the page. */
export function SecurityRail() {
  const { t } = useTranslation('settings')
  const { data: twoFactor } = useTwoFactorStatus()
  const { data: passkeys } = usePasskeys()
  const { data: session } = useSession()

  return (
    <PageRail>
      <PageRailSection title={t('securityPage.rail.protection')}>
        <PageRailRow label={t('securityPage.rail.twoFactor')}>
          <Badge variant={twoFactor.enabled ? 'success' : 'warning'}>
            {twoFactor.enabled
              ? t('securityPage.rail.on')
              : t('securityPage.rail.off')}
          </Badge>
        </PageRailRow>
        <PageRailRow label={t('securityPage.rail.passkeys')}>
          {passkeys.length}
        </PageRailRow>
        <PageRailRow label={t('securityPage.rail.signedIn')}>
          {session.username}
        </PageRailRow>
        <PageRailRow label={t('securityPage.rail.until')}>
          {formatAbsolute(session.expires_at)}
        </PageRailRow>
      </PageRailSection>
      <PageRailSection title={t('securityPage.rail.jump')}>
        <ul className="space-y-1.5">
          <li>
            <a href="#sessions" className={linkClass}>
              {t('securityPage.rail.sessionsLink')}
            </a>
          </li>
          <li>
            <Link
              to="/settings/account"
              hash="two-factor"
              className={linkClass}
            >
              {t('securityPage.rail.twoFactorLink')}
            </Link>
          </li>
          <li>
            <Link to="/settings/account" hash="passkeys" className={linkClass}>
              {t('securityPage.rail.passkeysLink')}
            </Link>
          </li>
        </ul>
      </PageRailSection>
    </PageRail>
  )
}

/** GeneralRail is the telemetry column: system, capacity and network readouts from data already loaded here. */
export function GeneralRail() {
  const { t } = useTranslation('settings')
  const { data: status } = useSystemStatus()
  const updates = useQuery(updatesQueryOptions())
  const certs = useQuery(certificatesQueryOptions())
  const version = updates.data?.current_version
  const total = status.data_dir_total_bytes
  const free = status.data_dir_free_bytes
  const hasDisk = total !== undefined && total > 0 && free !== undefined
  const used = hasDisk ? total - free : 0
  const usedPercent = hasDisk ? Math.round((used / total) * 100) : 0
  const docker = status.docker_disk_usage
  const dockerTotal = docker
    ? docker.images_total_bytes +
      docker.containers_total_bytes +
      docker.volumes_total_bytes +
      docker.build_cache_total_bytes
    : 0
  const dockerReclaimable = docker
    ? docker.images_reclaimable_bytes +
      docker.containers_reclaimable_bytes +
      docker.volumes_reclaimable_bytes +
      docker.build_cache_reclaimable_bytes
    : 0
  const certList = certs.data ?? []
  const certsAtRisk = certList.filter((c) => c.status !== 'healthy').length

  return (
    <TelemetryPanel label={t('generalPage.rail.label')}>
      <TelemetrySection title={t('generalPage.rail.system')}>
        <TelemetryRow label={t('generalPage.rail.url')}>
          {window.location.origin}
        </TelemetryRow>
        {version ? (
          <TelemetryRow label={t('generalPage.rail.version')}>
            {version}
          </TelemetryRow>
        ) : null}
        {updates.data ? (
          <TelemetryRow
            label={t('generalPage.rail.updates')}
            state={updates.data.update_available ? 'warn' : 'ok'}
          >
            {updates.data.update_available
              ? t('generalPage.rail.updateAvailable')
              : t('generalPage.rail.upToDate')}
          </TelemetryRow>
        ) : null}
        <TelemetryLink
          label={t('generalPage.rail.docker')}
          state={status.docker_connected ? 'ok' : 'fault'}
          stateText={
            status.docker_connected
              ? t('generalPage.rail.nominal')
              : t('generalPage.rail.offline')
          }
        />
        <TelemetryLink
          label={t('generalPage.rail.secrets')}
          state={status.secrets_configured ? 'ok' : 'warn'}
          stateText={
            status.secrets_configured
              ? t('generalPage.rail.nominal')
              : t('generalPage.rail.degraded')
          }
        />
      </TelemetrySection>
      {hasDisk || docker ? (
        <TelemetrySection title={t('generalPage.rail.capacity')}>
          {hasDisk ? (
            <TelemetryGauge
              label={t('generalPage.rail.disk')}
              fraction={used / total}
              state={diskState(usedPercent)}
              valueText={t('generalPage.rail.diskValue', {
                used: formatBytes(used),
                total: formatBytes(total),
                percent: usedPercent,
              })}
            />
          ) : null}
          {hasDisk ? (
            <TelemetryRow label={t('generalPage.rail.diskFree')}>
              {formatBytes(free)}
            </TelemetryRow>
          ) : null}
          {docker ? (
            <TelemetryRow label={t('generalPage.rail.dockerStorage')}>
              {t('generalPage.rail.dockerStorageValue', {
                total: formatBytes(dockerTotal),
                reclaimable: formatBytes(dockerReclaimable),
              })}
            </TelemetryRow>
          ) : null}
        </TelemetrySection>
      ) : null}
      {certList.length > 0 ? (
        <TelemetrySection title={t('generalPage.rail.network')}>
          <TelemetryRow
            label={t('generalPage.rail.certificates')}
            state={certsAtRisk > 0 ? 'warn' : 'ok'}
          >
            {certsAtRisk > 0
              ? t('generalPage.rail.certsAtRisk', {
                  count: certsAtRisk,
                  total: certList.length,
                })
              : t('generalPage.rail.certsOk', { count: certList.length })}
          </TelemetryRow>
        </TelemetrySection>
      ) : null}
      <TelemetrySection title={t('generalPage.rail.docs')}>
        <TelemetryRow label={t('generalPage.rail.guide')}>
          <HelpLink
            path="/troubleshooting"
            label={t('generalPage.help')}
            variant="inline"
          />
        </TelemetryRow>
      </TelemetrySection>
    </TelemetryPanel>
  )
}

/** BackupTargetsRail counts targets and points to where backups run and are verified. */
export function BackupTargetsRail({ targets }: { targets: BackupTarget[] }) {
  const { t } = useTranslation('settings')
  const providers = Array.from(new Set(targets.map((x) => x.provider)))

  return (
    <PageRail>
      <PageRailSection
        title={t('backupTargetsPage.rail.overview', { ns: 'settingsSections' })}
      >
        <PageRailRow label={t('backupTargetsPage.rail.count')}>
          {targets.length}
        </PageRailRow>
        {providers.length > 0 ? (
          <PageRailRow label={t('backupTargetsPage.rail.providers')}>
            {providers
              .map((p) => t(`backupTargetsPage.rail.provider.${p}`))
              .join(', ')}
          </PageRailRow>
        ) : null}
      </PageRailSection>
      <PageRailSection title={t('backupTargetsPage.rail.status')}>
        <p className="text-sm text-muted-foreground">
          {t('backupTargetsPage.rail.statusBody')}
        </p>
        <Link to="/backups" className={linkClass}>
          {t('backupTargetsPage.rail.statusLink')}
        </Link>
      </PageRailSection>
      <PageRailSection title={t('backupTargetsPage.rail.docs')}>
        <HelpLink
          path="/backups-and-storage"
          label={t('backupTargetsPage.help')}
          variant="inline"
        />
      </PageRailSection>
    </PageRail>
  )
}
