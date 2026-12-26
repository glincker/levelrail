import { useTranslation } from 'react-i18next'
import { LockGlassIcon } from '@thesvg/ui-react'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Switch } from '@/components/ui/switch'
import { toast } from '@/components/ui/toast'
import { useExecAccess, useSetExecAccess } from '../queries/execAccess'

// ExecAccessCard is the opt-out toggle for shell/exec access (GET/PUT
// /api/v1/apps/{name}/exec-access): on by default, the opposite shape
// AutoRollbackCard's own "Enabled" toggle establishes for its opt-in
// feature. Turning this off blocks POST .../exec and the interactive
// terminal for this app even for a caller whose IAM abilities would
// otherwise allow it (internal/api/exec.go's requireExecAccess), so
// disabling it is a deliberate, separate step from ordinary app
// permissions. Rendered above AppTerminal/ExecPanel on the Exec route.
export function ExecAccessCard({ appName }: { appName: string }) {
  const { t } = useTranslation('uiShared', { keyPrefix: 'execAccess' })
  const setting = useExecAccess(appName)
  const setExecAccess = useSetExecAccess(appName)

  function toggle(next: boolean) {
    setExecAccess.mutate(next, {
      onSuccess: () => {
        toast.add({
          title: next ? t('on') : t('off'),
          type: 'success',
        })
      },
      onError: (error) => {
        toast.add({
          title: t('failed'),
          description: error.message,
          type: 'error',
        })
      },
    })
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <LockGlassIcon className="size-5 text-muted-foreground" />
          {t('title')}
        </CardTitle>
      </CardHeader>
      <CardContent>
        <div className="space-y-2">
          <div className="flex items-center justify-between gap-4">
            <p className="text-sm font-medium text-foreground">
              {t('enabled')}
            </p>
            <Switch
              checked={setting.data.enabled}
              onCheckedChange={toggle}
              disabled={setExecAccess.isPending}
              aria-label={t('label')}
            />
          </div>
          <p className="max-w-prose text-sm text-muted-foreground">
            {t('help')}
          </p>
        </div>
      </CardContent>
    </Card>
  )
}
