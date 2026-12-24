import { useState } from 'react'
import { PauseGlassIcon, PlayGlassIcon } from '@thesvg/ui-react'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { Button } from '@/components/ui/button'
import { InfoTip } from '@/components/kit'
import { toast } from '@/components/ui/toast'
import { useStartProject, useStopProject } from '../queries/projects'
import type { ProjectLifecycleResult } from '../types/projectDetail'
import { SkippedAppsDialog } from './RestartProjectButton'

// One project's pause/resume actions: stop or start every app and
// database filed under it in one call (POST /api/v1/projects/{id}/stop
// and .../start). Unlike StopStartAppButton's single toggle, this always
// shows both actions rather than one based on current state: a
// database's own suspended flag isn't in GET /api/v1/databases' response
// yet (only an app's is), so there is no reliable "is everything in this
// project currently stopped" signal to toggle on. Not a confirm dialog,
// the same reasoning StopStartAppButton gives: stopping is not
// destructive, every desired-state row survives untouched.
export function PauseResumeProjectButton({
  id,
  name,
  running,
}: {
  id: string
  name: string
  /** When set, only the action that applies now is shown; unset shows both. */
  running?: boolean
}) {
  const t = useUntypedNamespaceT('projectClone')
  const stopProject = useStopProject()
  const startProject = useStartProject()
  const tr = useUntypedNamespaceT('resources')
  const [skipped, setSkipped] = useState<
    (NonNullable<ProjectLifecycleResult['skipped_apps']>[number] & {
      database?: boolean
    })[]
  >([])
  const [forced, setForced] = useState(false)
  const [notStarted, setNotStarted] = useState<
    NonNullable<ProjectLifecycleResult['skipped_apps']>
  >([])

  const counts = (result: ProjectLifecycleResult) => ({
    apps: t('lifecycle.apps', { count: result.succeeded_apps.length }),
    databases: t('lifecycle.databases', {
      count: result.succeeded_databases.length,
    }),
  })

  function stop(force: boolean) {
    stopProject.mutate(
      { id, force },
      {
        onSuccess: (result) => {
          setForced(force)
          setSkipped([
            ...(result.skipped_apps ?? []),
            ...(result.skipped_databases ?? []).map((d) => ({
              ...d,
              database: true,
            })),
          ])
          toast.add({
            title: t('lifecycle.stoppingToast', { name, ...counts(result) }),
            type: 'success',
          })
        },
        onError: (error) => {
          toast.add({ title: error.message, type: 'error' })
        },
      },
    )
  }

  return (
    <div className="flex items-center gap-2">
      {running === false ? null : (
        <Button
          variant="outline"
          size="sm"
          disabled={stopProject.isPending}
          onClick={() => stop(false)}
        >
          <PauseGlassIcon className="size-5" aria-hidden="true" />
          {t(stopProject.isPending ? 'lifecycle.stopping' : 'lifecycle.stop')}
        </Button>
      )}
      {running === true ? null : (
        <Button
          variant="outline"
          size="sm"
          disabled={startProject.isPending}
          onClick={() => {
            startProject.mutate(
              { id },
              {
                onSuccess: (result) => {
                  setNotStarted(result.skipped_apps ?? [])
                  if (result.released_apps?.length) {
                    toast.add({
                      title: t('lifecycle.releasedToast', {
                        apps: result.released_apps.join(', '),
                      }),
                      type: 'warning',
                    })
                  }
                  toast.add({
                    title: t('lifecycle.startingToast', {
                      name,
                      ...counts(result),
                    }),
                    type: 'success',
                  })
                },
                onError: (error) => {
                  toast.add({ title: error.message, type: 'error' })
                },
              },
            )
          }}
        >
          <PlayGlassIcon className="size-5" aria-hidden="true" />
          {t(startProject.isPending ? 'lifecycle.starting' : 'lifecycle.start')}
        </Button>
      )}
      <SkippedAppsDialog
        skipped={skipped}
        title={tr('projectRestart.stopSkippedTitle')}
        description={tr('projectRestart.stopSkippedDescription')}
        forceLabel={tr('projectRestart.stopForce')}
        pending={stopProject.isPending}
        onForce={forced ? undefined : () => stop(true)}
        onClose={() => setSkipped([])}
      />
      <SkippedAppsDialog
        skipped={notStarted}
        title={t('lifecycle.startSkippedTitle')}
        description={t('lifecycle.startSkippedDescription')}
        pending={startProject.isPending}
        onClose={() => setNotStarted([])}
      />
      <InfoTip label={t('lifecycleHintLabel')} side="bottom">
        {t('lifecycleDatabaseHint')}
      </InfoTip>
    </div>
  )
}
