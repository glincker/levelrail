import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'

export type AgentWay = 'cli' | 'mcp'

const WAYS: readonly AgentWay[] = ['cli', 'mcp']

export function AgentWayChooser({
  value,
  onChange,
}: Readonly<{ value: AgentWay; onChange: (way: AgentWay) => void }>) {
  const { t } = useTranslation('agentWay', { useSuspense: false })
  return (
    <fieldset className="grid gap-2 sm:grid-cols-2">
      <legend className="sr-only">{t('choose')}</legend>
      {WAYS.map((way) => (
        <label
          key={way}
          className="flex cursor-pointer flex-col gap-1 rounded-lg border border-border p-3 has-checked:border-state-accent has-checked:bg-state-selected has-focus-visible:ring-3 has-focus-visible:ring-ring/50"
        >
          <span className="flex flex-wrap items-center gap-2 text-sm font-medium">
            <input
              type="radio"
              name="agent-way"
              className="sr-only"
              checked={value === way}
              onChange={() => {
                onChange(way)
              }}
            />
            {t(`${way}.title`)}
            <Badge variant={way === 'cli' ? 'success' : 'outline'}>
              {t(`${way}.badge`)}
            </Badge>
          </span>
          <span className="text-xs text-muted-foreground">
            {t(`${way}.tradeoff`)}
          </span>
        </label>
      ))}
    </fieldset>
  )
}

// ref: 71f3a1f53140
