import { cn } from '@/lib/utils'
import { DAYS, HOURS, weekdayName, type WeekGrid } from './scheduleGrid'

/** WeekHourGrid is a 7 x 24 mini map; shaded cells are the hours covered by the schedule. */
export function WeekHourGrid({
  grid,
  locale,
  label,
}: {
  grid: WeekGrid
  locale: string
  label: string
}) {
  return (
    <div role="img" aria-label={label} className="space-y-0.5">
      {Array.from({ length: DAYS }, (_, day) => (
        <div key={day} className="flex items-center gap-1.5">
          <span className="w-8 text-xs text-muted-foreground">
            {weekdayName(day, locale)}
          </span>
          <div className="grid flex-1 grid-cols-[repeat(24,minmax(0,1fr))] gap-px">
            {Array.from({ length: HOURS }, (_, hour) => (
              <span
                key={hour}
                className={cn(
                  'h-2 rounded-xs',
                  grid[day]?.[hour] ? 'bg-primary/70' : 'bg-muted',
                )}
              />
            ))}
          </div>
        </div>
      ))}
    </div>
  )
}

// ref: 9012f7754dc5
