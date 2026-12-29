import { Link } from '@tanstack/react-router'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  ArrowLeftRightGlassIcon,
  LayersGlassIcon,
  ShieldAlertGlassIcon,
} from '@thesvg/ui-react'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import {
  useCreateEnvironmentLadder,
  useEnvironments,
  useSetDefaultEnvironment,
} from '../queries/environments'
import { projectDetailQueryOptions } from '../queries/projects'
import { appListQueryOptions } from '../queries/apps'
import { statusBucket } from '../lib/appsListView'
import { CreateEnvironmentDialog } from './CreateEnvironmentDialog'
import { DeleteEnvironmentDialog } from './DeleteEnvironmentDialog'
import { LoadError } from './LoadError'

// A project's environments (staging, production, ...), primed by
// routes/projects/$id.tsx's own loader via environmentListQueryOptions,
// the same suspense shape that route already uses for apps/databases.
// Tagging an app with one happens on the app's own Overview page
// (MoveToEnvironmentDialog), not here, mirroring how project assignment
// itself is set from an app/database's Overview, not from this page.
export function ProjectEnvironmentsPanel({ projectId }: { projectId: string }) {
  const { data: environments } = useEnvironments(projectId)
  const ladder = useCreateEnvironmentLadder(projectId)
  const { t } = useTranslation('environments')
  const projectQuery = useQuery(projectDetailQueryOptions(projectId))
  const project = projectQuery.data
  const setDefault = useSetDefaultEnvironment(projectId)
  const appsQuery = useQuery(appListQueryOptions())
  const apps = appsQuery.data
  // Without these the failing badges and the default mark are silently missing.
  const failed = [projectQuery, appsQuery].find((q) => q.isError && !q.data)
  const failingIn = (envId: string) =>
    (apps ?? []).filter(
      (a) => a.environment_id === envId && statusBucket(a) === 'failing',
    ).length
  const defaultId = project?.default_environment_id
  const names = new Set(environments.map((e) => e.name.toLowerCase()))
  const ladderComplete = ['dev', 'staging', 'production'].every((n) =>
    names.has(n),
  )

  const ladderButton = ladderComplete ? null : (
    <Button
      variant="outline"
      size="sm"
      disabled={ladder.isPending}
      onClick={() =>
        ladder.mutate(undefined, {
          onError: (err) =>
            toast.add({
              title: t('panel.ladderFailed'),
              description: err.message,
              type: 'error',
            }),
        })
      }
    >
      {t('panel.ladder')}
    </Button>
  )

  return (
    <Card>
      <CardHeader className="flex flex-row flex-wrap items-center justify-between gap-3 space-y-0">
        <CardTitle className="flex items-center gap-2">
          <LayersGlassIcon className="size-5" />
          {t('panel.title')}
        </CardTitle>
        <div className="flex items-center gap-2">
          {environments.length >= 2 ? (
            <Button
              variant="outline"
              size="sm"
              nativeButton={false}
              render={
                <Link
                  to="/projects/$id/environments/compare"
                  params={{ id: projectId }}
                />
              }
            >
              <ArrowLeftRightGlassIcon
                className="size-5"
                data-icon="inline-start"
              />
              {t('panel.compare')}
            </Button>
          ) : null}
          {environments.length > 0 ? ladderButton : null}
          <CreateEnvironmentDialog projectId={projectId} />
        </div>
      </CardHeader>
      <CardContent className="space-y-3">
        {failed ? (
          <LoadError
            error={failed.error}
            onRetry={() => void failed.refetch()}
          />
        ) : null}
        {environments.length === 0 ? (
          <div className="flex flex-wrap items-center gap-3 text-sm text-muted-foreground">
            <span>{t('panel.empty')}</span>
            {ladderButton}
          </div>
        ) : (
          <div className="flex flex-wrap gap-2">
            {environments.map((env) => (
              <Badge
                key={env.id}
                variant="outline"
                className="gap-1.5 py-1 pr-1"
              >
                <Link
                  to="/projects/$id/environments/$envId"
                  params={{ id: projectId, envId: env.id }}
                  className="flex items-center gap-1 hover:underline"
                >
                  {env.protected ? (
                    <ShieldAlertGlassIcon
                      className="size-5 text-destructive"
                      aria-label={t('panel.protected')}
                    />
                  ) : null}
                  {env.name}
                </Link>
                {failingIn(env.id) > 0 ? (
                  <Badge variant="destructive">
                    {t('panel.failing', { count: failingIn(env.id) })}
                  </Badge>
                ) : null}
                {env.id === defaultId ? (
                  <Badge variant="muted">{t('panel.default')}</Badge>
                ) : (
                  <Button
                    type="button"
                    variant="ghost"
                    size="sm"
                    disabled={setDefault.isPending}
                    aria-label={t('panel.makeDefaultLabel', {
                      name: env.name,
                    })}
                    onClick={() => {
                      setDefault.mutate(env.id, {
                        onSuccess: () =>
                          toast.add({
                            title: t('panel.defaultSet', { name: env.name }),
                            type: 'success',
                          }),
                        onError: (err) =>
                          toast.add({ title: err.message, type: 'error' }),
                      })
                    }}
                  >
                    {t('panel.makeDefault')}
                  </Button>
                )}
                <DeleteEnvironmentDialog
                  id={env.id}
                  name={env.name}
                  projectId={projectId}
                />
              </Badge>
            ))}
          </div>
        )}
      </CardContent>
    </Card>
  )
}
