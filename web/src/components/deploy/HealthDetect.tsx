import { useTranslation } from 'react-i18next'
import { PreviewApply } from '@/components/PreviewApply'
import { apiRequest } from '../../lib/apiRequest'

interface Detect {
  proposed_path?: string
  current_path?: string
}

export function HealthDetect({ appName }: { appName: string }) {
  const { t } = useTranslation('hostFixes')
  const url = `/api/v1/apps/${encodeURIComponent(appName)}/health/detect`
  const options = { fallbackMessage: t('health.failed') }
  return (
    <PreviewApply<Detect>
      openLabel={t('health.open')}
      applyLabel={t('health.apply')}
      load={() => apiRequest<Detect>(url, options)}
      describe={(p) => (
        <p className="text-muted-foreground">
          {p.proposed_path
            ? t('health.plan', { path: p.proposed_path })
            : t('health.none')}
        </p>
      )}
      canApply={(p) => !!p.proposed_path && !p.current_path}
      apply={(p) =>
        apiRequest<Detect>(url, {
          ...options,
          method: 'POST',
          body: { path: p.proposed_path, confirm: true },
        })
      }
      done={(r) => <p>{t('health.done', { path: r.current_path })}</p>}
    />
  )
}

// ref: 62ae693a37c9
