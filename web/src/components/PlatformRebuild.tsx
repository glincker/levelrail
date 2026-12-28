import { useTranslation } from 'react-i18next'
import { PreviewApply } from '@/components/PreviewApply'
import { apiRequest } from '../lib/apiRequest'

interface PlatformFix {
  node_arch?: string
  can_rebuild: boolean
  reason?: string
}

export function PlatformRebuild({ appName }: { appName: string }) {
  const { t } = useTranslation('hostFixes')
  const base = `/api/v1/apps/${encodeURIComponent(appName)}`
  const options = { fallbackMessage: t('platform.failed') }
  return (
    <PreviewApply<PlatformFix, PlatformFix>
      openLabel={t('platform.open')}
      applyLabel={t('platform.apply')}
      load={() => apiRequest<PlatformFix>(`${base}/platform-fix`, options)}
      describe={(p) => (
        <p className="text-muted-foreground">
          {p.can_rebuild ? t('platform.plan', { arch: p.node_arch }) : p.reason}
        </p>
      )}
      canApply={(p) => p.can_rebuild}
      apply={async () => {
        const saved = await apiRequest<PlatformFix>(`${base}/platform-fix`, {
          ...options,
          method: 'POST',
        })
        await apiRequest(`${base}/git-source/deploy`, {
          ...options,
          method: 'POST',
        })
        return saved
      }}
      done={(r) => <p>{t('platform.done', { arch: r.node_arch })}</p>}
    />
  )
}

// ref: d654615de44f
