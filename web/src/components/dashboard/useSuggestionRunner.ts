import { useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { usePaletteAppActions } from '../../hooks/usePaletteAppActions'
import { setAiChatSeed } from '../../lib/aiChatSeed'
import { openCopyRetry } from '../../lib/copyRetry'
import type { ActionSpec } from '../../lib/fleetSuggestions'

export function useSuggestionRunner(): (spec: ActionSpec) => void {
  const navigate = useNavigate()
  const { restartApp, redeployApp } = usePaletteAppActions()
  const queryClient = useQueryClient()
  const { t } = useTranslation('dashboard')
  return (spec) => {
    switch (spec.kind) {
      case 'restart':
        restartApp(spec.app)
        return
      case 'redeploy':
        redeployApp(spec.app, spec.image)
        return
      case 'logs':
        void navigate({ to: '/apps/$name/logs', params: { name: spec.app } })
        return
      case 'deploys':
        void navigate({ to: '/apps/$name/deploys', params: { name: spec.app } })
        return
      case 'node':
        void navigate({ to: '/nodes/$id', params: { id: spec.id } })
        return
      case 'domains':
        void navigate({ to: '/domains' })
        return
      case 'route':
        void navigate({ to: spec.to })
        return
      case 'path':
        void navigate({ to: spec.to, search: spec.search })
        return
      case 'copy-retry':
        openCopyRetry(spec.database)
        return
      case 'backup-now':
      case 'drill-now':
        void import('../../lib/rowRuns').then(({ runRowAction }) =>
          runRowAction(spec.kind, spec.database, queryClient, t),
        )
        return
      case 'run-task':
        void import('../../lib/rowRuns').then(({ runTaskAction }) =>
          runTaskAction(spec.app, spec.taskId, queryClient, t),
        )
        return
      case 'cleanup':
        void navigate({ to: '/settings/cleanup', search: { tab: 'disk' } })
        return
      case 'system':
        void navigate({ to: '/settings/system-status' })
        return
      case 'ask-ai':
        setAiChatSeed(spec.message)
        void navigate({ to: '/ai-assistant' })
        return
    }
  }
}
