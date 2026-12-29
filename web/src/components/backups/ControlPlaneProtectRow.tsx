import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { controlPlaneDrQueryOptions } from '../../queries/controlPlaneDr'

/** Warns that Levelrail itself has no off-box copy; hidden when unreadable. */
export function ControlPlaneProtectRow({
  onNavigate,
}: {
  onNavigate: () => void
}) {
  const { t } = useTranslation('backups')
  const { data } = useQuery({ ...controlPlaneDrQueryOptions(), retry: false })
  if (data?.enabled !== false) return null
  return (
    <div className="flex flex-wrap items-center justify-between gap-2 rounded-md border border-border px-3 py-2 text-sm">
      <span>{t('protectAll.controlPlane.off')}</span>
      <Link
        to="/settings/control-plane-backup"
        hash="offbox"
        className="font-medium underline underline-offset-4"
        onClick={onNavigate}
      >
        {t('protectAll.controlPlane.setUp')}
      </Link>
    </div>
  )
}

// ref: 90ab599ac6a3
