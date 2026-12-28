import { useTranslation } from 'react-i18next'
import { PreviewApply } from '@/components/PreviewApply'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { apiRequest } from '../../lib/apiRequest'
import { formatMiB } from '../../lib/models'
import { useHostStepUp } from '../../hooks/useHostStepUp'
import { HostStepUpDialog } from './HostStepUpDialog'

interface DiskPlan {
  device?: string
  unused_bytes: number
  can_grow: boolean
  reason?: string
  manual_steps?: string[]
}

export function GrowDiskCard({ nodeId }: { nodeId: string }) {
  const { t } = useTranslation('hostFixes')
  const url = `/api/v1/nodes/${encodeURIComponent(nodeId)}/disk/grow`
  const options = { fallbackMessage: t('disk.failed') }
  const stepUp = useHostStepUp()
  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('disk.title')}</CardTitle>
      </CardHeader>
      <CardContent>
        <PreviewApply<DiskPlan>
          openLabel={t('disk.open')}
          applyLabel={t('disk.apply')}
          confirmWord="GROW"
          load={() => apiRequest<DiskPlan>(url, options)}
          describe={(p) => (
            <div className="space-y-1 text-muted-foreground">
              <p>
                {p.can_grow
                  ? t('disk.plan', {
                      size: formatMiB(p.unused_bytes / 1048576),
                      device: p.device,
                    })
                  : p.reason}
              </p>
              {p.manual_steps?.map((s) => (
                <code key={s} className="block font-mono text-xs">
                  {s}
                </code>
              ))}
            </div>
          )}
          canApply={(p) => p.can_grow}
          apply={() =>
            stepUp.run(() =>
              apiRequest<DiskPlan>(url, {
                ...options,
                method: 'POST',
                body: { confirm: 'GROW' },
              }),
            )
          }
          done={() => <p>{t('disk.done')}</p>}
        />
        <HostStepUpDialog waiting={stepUp.waiting} />
      </CardContent>
    </Card>
  )
}

// ref: 18af13b99a7c
