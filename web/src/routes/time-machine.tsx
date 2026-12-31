import { createFileRoute, useNavigate } from '@tanstack/react-router'
import { TimeMachineView } from '../components/timeMachine/TimeMachineView'

export const Route = createFileRoute('/time-machine')({
  validateSearch: (
    search: Record<string, unknown>,
  ): { id?: number; tab?: 'now' } => {
    const id = Number(search.id)
    return {
      ...(Number.isInteger(id) && id > 0 ? { id } : {}),
      ...(search.tab === 'now' ? { tab: 'now' as const } : {}),
    }
  },
  component: TimeMachinePage,
})

function TimeMachinePage() {
  const { id, tab } = Route.useSearch()
  const navigate = useNavigate({ from: Route.fullPath })
  return (
    <TimeMachineView
      selectedId={id}
      tab={tab ?? 'change'}
      onSelect={(next) => void navigate({ search: { id: next, tab } })}
      onTab={(next) =>
        void navigate({
          search: { id, tab: next === 'now' ? 'now' : undefined },
          replace: true,
        })
      }
    />
  )
}

// ref: f19bf92b1ad5
