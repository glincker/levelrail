import { useTranslation } from 'react-i18next'
import type { DeployApprovalDecisionResult } from '../../types/deployApproval'

export type KeptVolumes = NonNullable<
  DeployApprovalDecisionResult['volumes_kept']
>

export function DeleteIncomplete({
  name,
  volumes,
  teardownPending,
}: Readonly<{ name: string; volumes: KeptVolumes; teardownPending: boolean }>) {
  const { t } = useTranslation(['common', 'compose'])
  return (
    <div className="space-y-1">
      {teardownPending ? (
        <p>{t('common:deleteApp.pendingTitle', { name })}</p>
      ) : null}
      {volumes.length > 0 ? (
        <p className="break-all">
          {t('compose:down.volumesKept', {
            volumes: volumes
              .map((v) => (v.node_name ? `${v.name} (${v.node_name})` : v.name))
              .join(', '),
          })}
        </p>
      ) : null}
    </div>
  )
}

// ref: 1b3dc9f526a7
