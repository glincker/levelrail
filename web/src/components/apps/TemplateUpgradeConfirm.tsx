import type { TFunction } from 'i18next'
import { useTranslation } from 'react-i18next'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import type {
  TemplateUpgradePlan,
  UpgradeServicePlan,
  useApplyTemplateUpgrade,
} from '../../queries/templateUpgrade'

function serviceLine(s: UpgradeServicePlan, t: TFunction<'deploys'>): string {
  const parts: string[] = []
  if (s.image?.from && s.image.to) {
    parts.push(`${s.image.from} -> ${s.image.to}`)
  } else if (s.image?.to) {
    parts.push(s.image.to)
  }
  const env = (s.env ?? []).filter((e) => e.action !== 'keep_user').length
  if (env > 0) parts.push(t('templateUpgrade.envCount', { count: env }))
  if (s.volumes?.length) {
    parts.push(t('templateUpgrade.volumeCount', { count: s.volumes.length }))
  }
  const fallback = t(
    `templateUpgrade.status.${s.status}` as 'templateUpgrade.status.changed',
  )
  return `${s.name}: ${parts.join(', ') || fallback}`
}

/** The risk diff an operator accepts before one app is upgraded. */
export function TemplateUpgradeConfirm({
  plan,
  apply,
  open,
  onOpenChange,
}: Readonly<{
  plan: TemplateUpgradePlan
  apply: ReturnType<typeof useApplyTemplateUpgrade>
  open: boolean
  onOpenChange: (open: boolean) => void
}>) {
  const { t } = useTranslation('deploys')
  const addedCaps = plan.added_capabilities ?? []
  const consequences = plan.services
    .filter((s) => s.status !== 'unchanged')
    .map((s) => serviceLine(s, t))
  if (addedCaps.length > 0) {
    consequences.push(
      t('templateUpgrade.capabilities', { caps: addedCaps.join(', ') }),
    )
  }
  return (
    <ConfirmDialog
      open={open}
      onOpenChange={onOpenChange}
      title={t('templateUpgrade.confirmTitle')}
      description={t('templateUpgrade.confirmBody', {
        risk: t(`templateUpgrade.risk.${plan.risk}`),
      })}
      consequences={consequences}
      confirmLabel={t('templateUpgrade.apply')}
      pendingLabel={t('templateUpgrade.applying')}
      pending={apply.isPending}
      error={apply.isError ? apply.error.message : null}
      onConfirm={() => {
        apply.mutate(
          { acceptRisk: true, acceptCapabilities: addedCaps },
          {
            onSuccess: () => {
              onOpenChange(false)
            },
          },
        )
      }}
    />
  )
}

// ref: 171541ae7817
