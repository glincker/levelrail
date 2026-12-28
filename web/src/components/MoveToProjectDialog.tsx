import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  ArrowLeftRightGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { Button } from '@/components/ui/button'
import { Combobox } from '@/components/ui/combobox'
import { toast } from '@/components/ui/toast'
import { LoadError } from '@/components/LoadError'
import { useSetAppProject } from '../queries/apps'
import { useSetDatabaseProject } from '../queries/databases'
import { useProjectListOptional } from '../queries/projects'
import { SharedEnvMoveImpact } from './SharedEnvMoveImpact'
import { sharedEnvLayers } from './sharedEnvImpactModel'

// base-ui can't use "" as an item value; "" means "no project" on the wire.
const NO_PROJECT_VALUE = '__none__'

export function MoveToProjectDialog({
  kind,
  name,
  currentProjectId,
  environmentId,
  ownKeys,
}: {
  kind: 'app' | 'database'
  name: string
  currentProjectId?: string
  environmentId?: string
  /** The app's own variable names, which shared ones never override. */
  ownKeys?: string[]
}) {
  const { t } = useTranslation('projectMove')
  const [open, setOpen] = useState(false)
  const [targetProjectId, setTargetProjectId] = useState(NO_PROJECT_VALUE)
  const setAppProject = useSetAppProject()
  const setDatabaseProject = useSetDatabaseProject()
  const mutation = kind === 'app' ? setAppProject : setDatabaseProject
  // Optional: a failed project list must not crash the page hosting the trigger.
  const projectList = useProjectListOptional()
  const projects = projectList.data ?? []

  function handleOpenChange(next: boolean) {
    setOpen(next)
    if (next) {
      setTargetProjectId(currentProjectId || NO_PROJECT_VALUE)
    } else {
      setAppProject.reset()
      setDatabaseProject.reset()
    }
  }

  const resolvedTarget =
    targetProjectId === NO_PROJECT_VALUE ? '' : targetProjectId
  const isNoop = (currentProjectId ?? '') === resolvedTarget

  const layersFor = (projectId: string) =>
    sharedEnvLayers({
      orgId: projects.find((p) => p.id === projectId)?.org_id,
      projectId,
      environmentId,
    })

  function handleMove() {
    mutation.mutate(
      { name, projectId: resolvedTarget },
      {
        onSuccess: () => {
          setOpen(false)
          toast.add({
            title: t(
              kind === 'app' ? 'toProject.appMoved' : 'toProject.databaseMoved',
              { name },
            ),
            type: 'success',
          })
        },
      },
    )
  }

  return (
    <>
      <Button
        type="button"
        variant="outline"
        size="sm"
        onClick={() => {
          handleOpenChange(true)
        }}
      >
        <ArrowLeftRightGlassIcon className="size-5" aria-hidden="true" />
        {t('toProject.trigger')}
      </Button>
      <ModalShell
        open={open}
        onOpenChange={handleOpenChange}
        size="sm"
        title={t('toProject.title', { name })}
        subtitle={t(
          kind === 'app'
            ? 'toProject.appDescription'
            : 'toProject.databaseDescription',
        )}
        focusBody
      >
        <div className="grid gap-4">
          {projectList.isError && !projectList.data ? (
            <LoadError
              error={projectList.error}
              onRetry={() => void projectList.refetch()}
            />
          ) : projects.length === 0 ? (
            <p className="text-sm text-muted-foreground">
              {t('toProject.noProjects')}
            </p>
          ) : (
            <div className="space-y-1.5">
              <label
                htmlFor="move-target-project"
                className="text-sm font-medium text-foreground"
              >
                {t('toProject.field')}
              </label>
              <Combobox
                id="move-target-project"
                value={targetProjectId}
                options={[
                  {
                    value: NO_PROJECT_VALUE,
                    label: currentProjectId
                      ? t('toProject.none')
                      : `${t('toProject.none')} ${t('toProject.current')}`,
                  },
                  ...projects.map((p) => ({ value: p.id, label: p.name })),
                ]}
                searchPlaceholder={t('toProject.search')}
                onValueChange={(value) => {
                  if (value) {
                    setTargetProjectId(value)
                  }
                }}
              />
            </div>
          )}

          {kind === 'app' && open && !isNoop ? (
            <SharedEnvMoveImpact
              before={layersFor(currentProjectId ?? '')}
              after={layersFor(resolvedTarget)}
              ownKeys={ownKeys}
            />
          ) : null}

          {mutation.isError ? (
            <p
              role="alert"
              className="flex items-start gap-1.5 text-sm text-destructive"
            >
              <TriangleAlertGlassIcon
                className="mt-0.5 size-6 shrink-0 text-tone-warning"
                aria-hidden="true"
              />
              {mutation.error.message}
            </p>
          ) : null}

          <ModalFooter>
            <Button
              type="button"
              variant="outline"
              onClick={() => {
                handleOpenChange(false)
              }}
            >
              {t('toProject.cancel')}
            </Button>
            <Button
              type="button"
              disabled={mutation.isPending || projects.length === 0 || isNoop}
              onClick={handleMove}
            >
              {t(mutation.isPending ? 'toProject.moving' : 'toProject.move')}
            </Button>
          </ModalFooter>
        </div>
      </ModalShell>
    </>
  )
}
