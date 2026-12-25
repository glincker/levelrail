import { useTranslation } from 'react-i18next'
import type { DeployApprovalResource } from '../../types/deployApproval'

/** The compose file and profiles a held deploy would run, against the profiles running now. */
export function ApprovalComposeChange({
  approval,
}: Readonly<{ approval: DeployApprovalResource }>) {
  const { t } = useTranslation('deploys')
  const { compose_path: path, profiles, deployed_profiles: before } = approval
  if (!profiles) return null
  const names = (list: string[]) =>
    list.length > 0 ? list.join(', ') : t('approvalCompose.none')
  const changed = before !== undefined && names(before) !== names(profiles)
  return (
    <span className="flex flex-col gap-0.5 text-xs break-words text-muted-foreground">
      {path ? <span>{t('approvalCompose.file', { path })}</span> : null}
      {changed ? (
        <span className="font-medium text-foreground">
          {t('approvalCompose.change', {
            before: names(before),
            after: names(profiles),
          })}
        </span>
      ) : (
        <span>{t('approvalCompose.profiles', { names: names(profiles) })}</span>
      )}
    </span>
  )
}

// ref: 2e4e4e075f5f
