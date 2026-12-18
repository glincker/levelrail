import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from '@/components/ui/toast'
import { useRestartProject } from '../../queries/projects'
import type { ProjectRestartResponse } from '../../types/projectDetail'
import { SkippedAppsDialog } from '../RestartProjectButton'

// Restart-all for a menu item: the skipped-apps dialog must outlive the closing menu, so it is returned separately.
export function useRestartAllProject(id: string) {
  const { t } = useTranslation('resources')
  const restartProject = useRestartProject()
  const [skipped, setSkipped] = useState<
    NonNullable<ProjectRestartResponse['skipped']>
  >([])
  const [forced, setForced] = useState(false)

  function restart(force: boolean) {
    restartProject.mutate(
      { id, force },
      {
        onSuccess: (result) => {
          setForced(force)
          setSkipped(result.skipped ?? [])
          if (result.failed && result.failed.length > 0) {
            toast.add({
              title: t('projectRestart.failed', {
                restarted: result.restarted_count,
                names: result.failed.join(', '),
              }),
              type: 'error',
            })
          } else if (result.restarted_count > 0) {
            toast.add({
              title: t('projectRestart.started', {
                restarted: result.restarted_count,
              }),
              type: 'success',
            })
          } else if (!result.skipped?.length) {
            toast.add({ title: t('projectRestart.none'), type: 'success' })
          }
        },
        onError: (error) => {
          toast.add({ title: error.message, type: 'error' })
        },
      },
    )
  }

  const dialog = (
    <SkippedAppsDialog
      skipped={skipped}
      description={t('projectRestart.skippedDescription')}
      forceLabel={t('projectRestart.force')}
      pending={restartProject.isPending}
      onForce={forced ? undefined : () => restart(true)}
      onClose={() => setSkipped([])}
    />
  )
  return {
    restart: () => restart(false),
    pending: restartProject.isPending,
    dialog,
  }
}

// ref: 44db93fa7509
