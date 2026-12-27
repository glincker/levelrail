import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  PageRail,
  PageRailRow,
  PageRailSection,
} from '@/components/shell/PageRail'
import { HelpLink } from '../HelpLink'
import type { BackupTarget } from '../../types/backupTarget'

const linkClass =
  'text-sm font-medium text-foreground underline underline-offset-4 hover:no-underline'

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
