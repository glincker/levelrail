import { useTranslation } from 'react-i18next'
import { ShieldAlertGlassIcon } from '@thesvg/ui-react'
import { Switch } from '@/components/ui/switch'
import { useSetEnvironmentProtected } from '../queries/environments'
import { toast } from '@/components/ui/toast'

// Toggles an environment's protected flag (PATCH
// /api/v1/environments/{id}, internal/api/environments.go's
// handleUpdateEnvironment): requires confirm: true on a deploy,
// rollback, or promotion targeting an app tagged with this environment,
// the same acknowledge-before-proceeding friction
// ProtectedEnvironmentNotice surfaces on those actions.
export function ProtectedEnvironmentToggle({
  id,
  name,
  protectedFlag,
  projectId,
}: {
  id: string
  name: string
  protectedFlag: boolean
  projectId: string
}) {
  const { t } = useTranslation('uiShared')
  const setProtected = useSetEnvironmentProtected(projectId)

  return (
    <label className="flex items-center gap-2 text-sm text-muted-foreground">
      <ShieldAlertGlassIcon
        className={protectedFlag ? 'size-5 text-destructive' : 'size-5'}
        aria-hidden="true"
      />
      {t('environment.protected')}
      <Switch
        checked={protectedFlag}
        disabled={setProtected.isPending}
        aria-label={t(
          protectedFlag ? 'environment.unprotect' : 'environment.protect',
          { name },
        )}
        onCheckedChange={(next) => {
          setProtected.mutate(
            { id, protected: next },
            {
              onSuccess: (updated) => {
                toast.add({
                  title: t(
                    updated.protected
                      ? 'environment.nowProtected'
                      : 'environment.nowUnprotected',
                    { name: updated.name },
                  ),
                  type: 'success',
                })
              },
              onError: (error) => {
                toast.add({
                  title: t('environment.updateFailed'),
                  description: error.message,
                  type: 'error',
                })
              },
            },
          )
        }}
      />
    </label>
  )
}
