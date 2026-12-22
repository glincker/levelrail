import { CloudGlassIcon, SunGlassIcon, ZapGlassIcon } from '@thesvg/ui-react'
import { cn } from '@/lib/utils'
import type { Weather } from '../../lib/dashboardGreeting'
import '../../styles/weatherMotion.css'

const TONE = {
  clear: 'text-tone-success',
  cloudy: 'text-tone-warning',
  // Muted on purpose: the problem line keeps the only red mark.
  stormy: 'text-muted-foreground',
} satisfies Record<Weather, string>

// Two drops tucked under the cloud, either side of the bolt.
const RAIN = [
  'left-3.5 [animation-delay:0ms]',
  'right-3.5 [animation-delay:650ms]',
]

/** The fleet's weather as a small glowing scene. */
export function WeatherMark({
  weather,
  label,
}: {
  weather: Weather
  label: string
}) {
  const storm = weather === 'stormy'
  return (
    <span
      role="img"
      aria-label={label}
      title={label}
      className={cn('relative block size-13 shrink-0', TONE[weather])}
    >
      {/* The halo stays faint on light surfaces and goes away for high contrast. */}
      <span
        aria-hidden="true"
        className="absolute -inset-1 opacity-25 dark:opacity-45 contrast-more:hidden"
      >
        <span className="absolute inset-2 rounded-full bg-current blur-xl motion-safe:animate-[wx-breathe_5s_ease-in-out_infinite]" />
      </span>
      {/* A near solid disc keeps the icon on a steady surface, whatever the glow does. */}
      <span
        aria-hidden="true"
        className="absolute inset-0 rounded-2xl bg-card/85 bg-gradient-to-br from-foreground/8 to-transparent ring-1 ring-current/30 shadow-[inset_0_1px_0_0_oklch(1_0_0/12%)] ring-inset backdrop-blur-md"
      />
      <span
        aria-hidden="true"
        className="absolute inset-0 drop-shadow-[0_1px_2px_oklch(0_0_0/35%)]"
      >
        {weather === 'clear' ? (
          <SunGlassIcon className="absolute inset-0 m-auto size-8 motion-safe:animate-[spin_28s_linear_infinite]" />
        ) : null}
        {weather === 'cloudy' ? (
          <>
            <SunGlassIcon className="absolute top-2 right-2 size-5.5 motion-safe:animate-[spin_28s_linear_infinite]" />
            <CloudGlassIcon className="absolute bottom-1.5 left-2 size-8 motion-safe:animate-[wx-drift_6s_ease-in-out_infinite]" />
          </>
        ) : null}
        {storm ? (
          <>
            <CloudGlassIcon className="absolute inset-x-0 top-1 mx-auto size-8 motion-safe:animate-[wx-drift_5s_ease-in-out_infinite]" />
            <ZapGlassIcon className="absolute inset-x-0 bottom-1.5 mx-auto size-5 text-tone-warning motion-safe:animate-[wx-strike_4s_linear_infinite]" />
          </>
        ) : null}
        {storm
          ? RAIN.map((place) => (
              <span
                key={place}
                className={cn(
                  'absolute bottom-3 h-1 w-0.5 rounded-full bg-current opacity-0 motion-safe:animate-[wx-fall_1.3s_linear_infinite]',
                  place,
                )}
              />
            ))
          : null}
      </span>
    </span>
  )
}

// ref: 8411e02e33db
