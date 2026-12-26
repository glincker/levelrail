import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import { toast } from '@/components/ui/toast'
import { useSetGitDeploySettings } from '../queries/gitDeploySettings'
import { useGitPushDecisions } from '../queries/gitPushDecisions'
import { formatDateTime } from '../lib/formatDate'
import { GitSkippedDeploy } from './GitSkippedDeploy'

const CODES = [
  'dependency_changed',
  'app_changed',
  'shared_file_changed',
  'unknown',
  'unrelated',
  'deploy_paths',
  'paths_ignored',
] as const

// The dependency filter switch and the recorded verdict of recent pushes.
export function GitPushFilterSection({
  appName,
  enabled,
}: Readonly<{ appName: string; enabled: boolean }>) {
  const { t } = useTranslation('gitSource')
  const save = useSetGitDeploySettings(appName)
  const decisions = useGitPushDecisions(appName)
  const onChange = (checked: boolean) => {
    save.mutate(
      { dependency_filter: checked },
      {
        onSuccess: () =>
          toast.add({ title: t('pushFilter.saved'), type: 'success' }),
        onError: (err) =>
          toast.add({
            title: t('pushFilter.failed'),
            description: err.message,
            type: 'error',
          }),
      },
    )
  }
  return (
    <div className="space-y-3 border-t pt-4">
      <div className="space-y-1">
        <div className="flex items-center gap-2">
          <Switch
            id="git-dependency-filter"
            checked={enabled}
            disabled={save.isPending}
            onCheckedChange={onChange}
          />
          <Label htmlFor="git-dependency-filter">{t('pushFilter.label')}</Label>
        </div>
        <p className="text-xs text-muted-foreground">{t('pushFilter.note')}</p>
      </div>
      <h4 className="text-sm font-medium">{t('pushFilter.recent')}</h4>
      {decisions.isError ? (
        <p role="alert" className="text-xs text-destructive">
          {t('pushFilter.loadFailed', { error: decisions.error.message })}
        </p>
      ) : decisions.data?.length === 0 ? (
        <p className="text-xs text-muted-foreground">{t('pushFilter.empty')}</p>
      ) : (
        <ul className="max-h-64 divide-y overflow-y-auto">
          {decisions.data?.map((d) => {
            const code = CODES.find((c) => c === d.code)
            return (
              <li
                key={`${d.commit_sha}-${d.created_at}`}
                className="flex flex-wrap items-center gap-x-3 gap-y-1 py-2 text-xs"
              >
                <Badge variant={d.rebuild ? 'default' : 'muted'}>
                  {d.rebuild
                    ? t('pushFilter.deployed')
                    : t('pushFilter.skipped')}
                </Badge>
                <code className="font-mono">{d.commit_sha.slice(0, 8)}</code>
                <span className="font-medium">
                  {code ? t(`pushFilter.codes.${code}`) : d.code}
                </span>
                <span className="text-muted-foreground">
                  {formatDateTime(d.created_at, undefined, d.created_at)}
                </span>
                <span className="w-full break-words text-muted-foreground">
                  {d.reason}
                </span>
                {!d.rebuild && d.commit_sha ? (
                  <GitSkippedDeploy appName={appName} sha={d.commit_sha} />
                ) : null}
              </li>
            )
          })}
        </ul>
      )}
    </div>
  )
}

// ref: d4cac4c31974
