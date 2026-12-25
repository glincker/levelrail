import { LevelrailLoader } from '@/components/ui/levelrail-loader'
import { cn } from '@/lib/utils'
import { useState, type ComponentProps } from 'react'
import { useTranslation } from 'react-i18next'
import { CircleAlertGlassIcon, CircleCheckGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import {
  Popover,
  PopoverContent,
  PopoverTitle,
  PopoverTrigger,
} from '@/components/ui/popover'
import { useOnboardingFlow } from './onboardingContext'
import { useSetupTasks, type TaskState } from './useSetupTasks'

// The wrapper takes the icon props (role, label) the loader does not.
function RunningIcon({ className, ...props }: ComponentProps<'span'>) {
  return (
    <span {...props} className={cn('inline-flex shrink-0', className)}>
      <LevelrailLoader decorative className="size-full" />
    </span>
  )
}

const ICONS = {
  running: RunningIcon,
  done: CircleCheckGlassIcon,
  failed: CircleAlertGlassIcon,
} as const
const TONES: Record<TaskState, string> = {
  running: 'size-5 text-brand',
  done: 'size-5 text-tone-success',
  failed: 'size-5 text-tone-danger',
}

/** SetupTray names what still runs while setup goes on and leaves once all of it is done; each entry opens the step it belongs to. */
export function SetupTray() {
  const { t } = useTranslation('onboarding')
  const { goTo } = useOnboardingFlow()
  const tasks = useSetupTasks()
  const [open, setOpen] = useState(false)
  const running = tasks.filter((task) => task.state === 'running')
  const failed = tasks.some((task) => task.state === 'failed')
  // A quiet "done" here would read as if the step on screen were done.
  if (running.length === 0 && !failed) return null
  const overall = failed ? 'failed' : 'running'
  const Icon = ICONS[overall]
  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger render={<Button type="button" variant="ghost" />}>
        <Icon aria-hidden="true" className={TONES[overall]} />
        <span role="status">
          {failed
            ? t('tray.failed')
            : running.length === 1
              ? running[0]?.label
              : t('tray.running', { n: running.length })}
        </span>
      </PopoverTrigger>
      <PopoverContent side="top" align="start" scrim={false}>
        <PopoverTitle>{t('tray.title')}</PopoverTitle>
        <ul className="space-y-0.5">
          {tasks.map((task) => {
            const TaskIcon = ICONS[task.state]
            return (
              <li key={task.id}>
                <button
                  type="button"
                  onClick={() => {
                    setOpen(false)
                    goTo(task.step)
                  }}
                  className="flex w-full items-center gap-2 rounded-md px-2 py-1.5 text-left outline-none hover:bg-foreground/6 focus-visible:ring-2 focus-visible:ring-ring"
                >
                  <TaskIcon
                    role="img"
                    aria-label={t(`tray.state.${task.state}`)}
                    className={TONES[task.state]}
                  />
                  <span className="min-w-0 flex-1 wrap-anywhere">
                    {task.label}
                  </span>
                </button>
              </li>
            )
          })}
        </ul>
      </PopoverContent>
    </Popover>
  )
}

// ref: 62645faeaaf8
