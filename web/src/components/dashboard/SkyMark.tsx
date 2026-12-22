import { MoonGlassIcon, SunDimGlassIcon, SunGlassIcon } from '@thesvg/ui-react'
import { cn } from '@/lib/utils'
import type { DayPart } from '../../lib/dashboardGreeting'
import '../../styles/skyMotion.css'

const SKY = {
  morning: { Icon: SunGlassIcon, tone: 'text-tone-warning' },
  afternoon: { Icon: SunGlassIcon, tone: 'text-tone-warning' },
  evening: { Icon: SunDimGlassIcon, tone: 'text-tone-warning' },
  late: { Icon: MoonGlassIcon, tone: 'text-(--glinr-accent-fg)' },
} satisfies Record<DayPart, { Icon: typeof SunGlassIcon; tone: string }>

/** The sky at this hour. Health is left to the problem line under the greeting. */
export function SkyMark({ part }: { part: DayPart }) {
  const { Icon, tone } = SKY[part]
  return (
    <span
      aria-hidden="true"
      className={cn('relative block size-13 shrink-0', tone)}
    >
      {/* The halo stays faint on light surfaces and goes away for high contrast. */}
      <span className="absolute -inset-1 opacity-25 dark:opacity-45 contrast-more:hidden">
        <span className="absolute inset-2 rounded-full bg-current blur-xl motion-safe:animate-[sky-breathe_5s_ease-in-out_infinite]" />
      </span>
      {/* A near solid disc keeps the icon on a steady surface, whatever the glow does. */}
      <span className="absolute inset-0 rounded-2xl bg-card/85 bg-gradient-to-br from-foreground/8 to-transparent ring-1 ring-current/30 shadow-[inset_0_1px_0_0_oklch(1_0_0/12%)] ring-inset backdrop-blur-md" />
      <span className="absolute inset-0 drop-shadow-[0_1px_2px_oklch(0_0_0/35%)]">
        <Icon
          className={cn(
            'absolute inset-0 m-auto size-8',
            part !== 'late' && 'motion-safe:animate-[spin_28s_linear_infinite]',
          )}
        />
      </span>
    </span>
  )
}

// ref: 7dc4689dd870
