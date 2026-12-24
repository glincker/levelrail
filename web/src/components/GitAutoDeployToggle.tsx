import { useTranslation } from 'react-i18next'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import { toast } from '@/components/ui/toast'
import { useSetGitDeploySettings } from '../queries/gitDeploySettings'
import type { GitSourceResource } from '../types/gitSource'

export function GitAutoDeployToggle({
  appName,
  source,
}: Readonly<{ appName: string; source: GitSourceResource }>) {
  const { t } = useTranslation('gitRepos')
  const save = useSetGitDeploySettings(appName)
  const mode = source.trigger_mode
  const on = mode !== 'manual'
  const status = on ? (mode === 'release' ? 'release' : 'push') : 'off'

  return (
    <div className="flex items-center gap-3">
      <Switch
        id="git-auto-deploy"
        checked={on}
        disabled={save.isPending}
        aria-describedby="git-auto-deploy-status"
        onCheckedChange={(next) => {
          save.mutate(
            { trigger_mode: next ? 'push' : 'manual' },
            {
              onError: (error) => {
                toast.add({
                  title: t('autoDeploy.failed'),
                  description: error.message,
                  type: 'error',
                })
              },
            },
          )
        }}
      />
      <div>
        <Label htmlFor="git-auto-deploy">{t('autoDeploy.label')}</Label>
        <p
          id="git-auto-deploy-status"
          className="text-xs text-muted-foreground"
        >
          {t(`autoDeploy.${status}`, { branch: source.branch })}
        </p>
      </div>
    </div>
  )
}

// ref: a83d04ba7394
