import { useTranslation } from 'react-i18next'
import { BotGlassIcon } from '@thesvg/ui-react'
import { Button } from './ui/button'

// One toggle chip per known agent name. Selecting the active chip clears the
// filter. Renders nothing when there are no agents to filter by.
export function AgentFilterChips({
  agents,
  active,
  onChange,
}: {
  agents: string[]
  active: string | undefined
  onChange: (agent: string | undefined) => void
}) {
  const { t: tp } = useTranslation('panelCopy')
  if (agents.length === 0) {
    return null
  }
  return (
    <div
      role="group"
      aria-label={tp('more.filterByAgent')}
      className="flex flex-wrap items-center gap-1.5"
    >
      {agents.map((name) => {
        const selected = name === active
        return (
          <Button
            key={name}
            type="button"
            size="sm"
            variant={selected ? 'default' : 'outline'}
            aria-pressed={selected}
            onClick={() => {
              onChange(selected ? undefined : name)
            }}
          >
            <BotGlassIcon className="size-5" aria-hidden="true" />
            {name}
          </Button>
        )
      })}
    </div>
  )
}
