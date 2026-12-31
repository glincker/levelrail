import { Suspense, lazy, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { FunnelGlassIcon } from '@thesvg/ui-react'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { Button } from '@/components/ui/button'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'
import { toast } from '@/components/ui/toast'
import { useUnsavedGuard } from '../hooks/useUnsavedGuard'
import { useGitSource } from '../queries/gitSources'
import { useSetGitDeploySettings } from '../queries/gitDeploySettings'
import type { GitDeploySettings } from '../types/gitSource'
import { InfoTip } from './kit'
import { GitPathFilterCheck } from './GitPathFilterCheck'

function toLines(list: string[]): string {
  return list.join('\n')
}

function fromLines(text: string): string[] {
  return text
    .split('\n')
    .map((l) => l.trim())
    .filter((l) => l !== '')
}

// Lazy: push decisions are below the form, keep them out of the route chunk.
const GitPushFilterSection = lazy(() =>
  import('./GitPushFilterSection').then((m) => ({
    default: m.GitPushFilterSection,
  })),
)

// GitDeploySettingsCard sets which pushes deploy by the files they changed,
// and whether deploy state is posted back to the git provider. It renders
// only once a git source is connected.
export function GitDeploySettingsCard({ appName }: { appName: string }) {
  const { t } = useTranslation('gitSource')
  const source = useGitSource(appName)
  if (!source.data) {
    return null
  }
  const current: GitDeploySettings = {
    deploy_paths: source.data.deploy_paths ?? [],
    deploy_paths_ignore: source.data.deploy_paths_ignore ?? [],
    report_status: source.data.report_status ?? true,
  }
  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <FunnelGlassIcon className="size-5 text-muted-foreground" />
          {t('deployFilters.title')}
          <InfoTip label={t('deployFilters.aboutLabel')}>
            {t('deployFilters.about')}
          </InfoTip>
        </CardTitle>
        <CardDescription>{t('deployFilters.description')}</CardDescription>
      </CardHeader>
      <CardContent className="space-y-4">
        <DeploySettingsForm
          key={JSON.stringify(current)}
          appName={appName}
          current={current}
        />
        <Suspense fallback={null}>
          <GitPushFilterSection
            appName={appName}
            enabled={source.data.dependency_filter === true}
          />
        </Suspense>
      </CardContent>
    </Card>
  )
}

function DeploySettingsForm({
  appName,
  current,
}: {
  appName: string
  current: GitDeploySettings
}) {
  const { t } = useTranslation('gitSource')
  const save = useSetGitDeploySettings(appName)
  const [paths, setPaths] = useState(toLines(current.deploy_paths))
  const [ignore, setIgnore] = useState(toLines(current.deploy_paths_ignore))
  const [report, setReport] = useState(current.report_status)

  const dirty =
    paths !== toLines(current.deploy_paths) ||
    ignore !== toLines(current.deploy_paths_ignore) ||
    report !== current.report_status

  // Compares what would be saved, so a trailing blank line never counts as an edit.
  const guard = useUnsavedGuard(
    toLines(fromLines(paths)) !== toLines(current.deploy_paths) ||
      toLines(fromLines(ignore)) !== toLines(current.deploy_paths_ignore) ||
      report !== current.report_status,
  )

  const submit = () =>
    save.mutate(
      {
        deploy_paths: fromLines(paths),
        deploy_paths_ignore: fromLines(ignore),
        report_status: report,
      },
      {
        onSuccess: () =>
          toast.add({
            title: t('deployFilters.saved'),
            type: 'success',
          }),
        onError: (e) =>
          toast.add({
            title: t('deployFilters.saveError'),
            description: e.message,
            type: 'error',
          }),
      },
    )

  return (
    <div className="space-y-4">
      {guard}
      <div className="grid gap-4 sm:grid-cols-2">
        <div className="space-y-1.5">
          <Label htmlFor="deploy-paths" className="flex items-center gap-1.5">
            {t('deployFilters.pathsLabel')}
            <InfoTip label={t('deployFilters.pathsAboutLabel')}>
              {t('deployFilters.pathsAbout')}
            </InfoTip>
          </Label>
          <Textarea
            id="deploy-paths"
            value={paths}
            onChange={(e) => setPaths(e.target.value)}
            rows={3}
            spellCheck={false}
            className="font-mono text-xs"
            placeholder="src/**"
          />
        </div>
        <div className="space-y-1.5">
          <Label
            htmlFor="deploy-paths-ignore"
            className="flex items-center gap-1.5"
          >
            {t('deployFilters.ignoreLabel')}
            <InfoTip label={t('deployFilters.ignoreAboutLabel')}>
              {t('deployFilters.ignoreAbout')}
            </InfoTip>
          </Label>
          <Textarea
            id="deploy-paths-ignore"
            value={ignore}
            onChange={(e) => setIgnore(e.target.value)}
            rows={3}
            spellCheck={false}
            className="font-mono text-xs"
            placeholder="docs/**"
          />
        </div>
      </div>
      <div className="flex items-center gap-2">
        <Switch
          id="deploy-report-status"
          checked={report}
          onCheckedChange={setReport}
          aria-label={t('deployFilters.reportSwitch')}
        />
        <Label
          htmlFor="deploy-report-status"
          className="flex items-center gap-1.5"
        >
          {t('deployFilters.reportLabel')}
          <InfoTip label={t('deployFilters.reportAboutLabel')}>
            {t('deployFilters.reportAbout')}
          </InfoTip>
        </Label>
      </div>
      <div>
        <Button size="sm" onClick={submit} disabled={!dirty || save.isPending}>
          {t(save.isPending ? 'deployFilters.saving' : 'deployFilters.save')}
        </Button>
      </div>
      <GitPathFilterCheck appName={appName} dirty={dirty} />
    </div>
  )
}
