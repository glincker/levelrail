import { useTranslation } from 'react-i18next'
import {
  ArchiveGlassIcon,
  CopyGlassIcon,
  ServerGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import { SelectableCard } from '@/components/ui/selectable-card'
import type { RestoreGoalId } from './restoreModel'

const ICONS = {
  copy: CopyGlassIcon,
  table: ArchiveGlassIcon,
  elsewhere: ServerGlassIcon,
  replace: TriangleAlertGlassIcon,
} as const

export function RestoreGoal({
  goals,
  selected,
  onSelect,
}: {
  goals: RestoreGoalId[]
  selected: RestoreGoalId
  onSelect: (goal: RestoreGoalId) => void
}) {
  const { t } = useTranslation('backupsToday')
  return (
    <fieldset>
      <legend className="mb-1 text-sm font-medium">{t('restore.goal')}</legend>
      <div className="grid gap-2 sm:grid-cols-3">
        {goals.map((goal) => {
          const Icon = ICONS[goal]
          return (
            <SelectableCard
              key={goal}
              selected={goal === selected}
              onSelect={() => {
                onSelect(goal)
              }}
              className="space-y-1 p-3"
            >
              <Icon className="size-6" aria-hidden="true" />
              <span className="block text-sm font-medium">
                {t(`restore.goals.${goal}`)}
              </span>
              <span className="block text-xs text-muted-foreground">
                {t(`restore.goalHint.${goal}`)}
              </span>
            </SelectableCard>
          )
        })}
      </div>
    </fieldset>
  )
}

// ref: 8dfed7a3945d
