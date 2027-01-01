import { useTranslation } from 'react-i18next'
import type { DeployApprovalResource } from '../../types/deployApproval'

/** The compose file, profiles and port choices a held deploy would apply. */
export function ApprovalComposeChange({
  approval,
}: Readonly<{ approval: DeployApprovalResource }>) {
  const { t } = useTranslation('deploys')
  const { compose_path: path, profiles, deployed_profiles: before } = approval
  const ports = approval.port_choices ?? []
  if (!profiles && ports.length === 0) return null
  const names = (list: string[]) =>
    list.length > 0 ? list.join(', ') : t('approvalCompose.none')
  let profileLine = null
  if (profiles) {
    const changed = before !== undefined && names(before) !== names(profiles)
    profileLine = changed ? (
      <span className="font-medium text-foreground">
        {t('approvalCompose.change', {
          before: names(before),
          after: names(profiles),
        })}
      </span>
    ) : (
      <span>{t('approvalCompose.profiles', { names: names(profiles) })}</span>
    )
  }
  return (
    <span className="flex flex-col gap-0.5 text-xs break-words text-muted-foreground">
      {path ? <span>{t('approvalCompose.file', { path })}</span> : null}
      {profileLine}
      {ports.length > 0 ? (
        <span className="flex flex-col font-medium text-foreground">
          <span>{t('approvalCompose.ports')}</span>
          {ports.map((line) => (
            <span key={line}>{line}</span>
          ))}
        </span>
      ) : null}
    </span>
  )
}

// ref: 2e4e4e075f5f
