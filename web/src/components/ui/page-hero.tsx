import '@/styles/material.css'
import '@/styles/page-hero.css'
import type { ReactNode } from 'react'
import { cn } from '@/lib/utils'

/** PageHero is the lead banner of a page about one thing: identity on the left, one next step in the middle, key numbers on the right. */
export function PageHero({
  children,
  middle,
  stats,
}: {
  children: ReactNode
  middle?: ReactNode
  /** HeroStats, or anything that sits on the right. */
  stats?: ReactNode
}) {
  return (
    <section className="page-hero @container/hero rounded-container p-1.5 shadow-(--elev-1)">
      <div className="page-hero-panel flex flex-col gap-4 rounded-element p-3 @4xl/hero:flex-row @4xl/hero:items-center @4xl/hero:gap-5 @4xl/hero:px-4">
        <div className="min-w-0 flex-1">{children}</div>
        {middle ? <div className="min-w-0 shrink-0">{middle}</div> : null}
        {stats ? <div className="min-w-0 shrink-0">{stats}</div> : null}
      </div>
    </section>
  )
}

/** HeroRing frames an avatar or logo in the hero colours, with an optional live dot. */
export function HeroRing({
  online = false,
  children,
}: {
  online?: boolean
  children: ReactNode
}) {
  return (
    <span className="page-hero-ring relative inline-flex shrink-0 rounded-full p-0.75">
      <span className="flex rounded-full bg-card p-0.5">{children}</span>
      {online ? (
        <span
          aria-hidden="true"
          className="absolute right-1.5 bottom-1.5 size-4 rounded-full border-2 border-card bg-tone-success-solid"
        />
      ) : null}
    </span>
  )
}

export function HeroStats({
  label,
  children,
}: {
  label: string
  children: ReactNode
}) {
  return (
    <ul
      aria-label={label}
      className="grid auto-cols-fr grid-flow-col gap-2 @4xl/hero:auto-cols-[minmax(6.5rem,auto)]"
    >
      {children}
    </ul>
  )
}

/** HeroStat is one real number that opens the place managing it. `render` supplies the link. */
export function HeroStat({
  icon,
  label,
  value,
  render,
}: {
  icon: ReactNode
  label: string
  value: ReactNode
  render: (props: { className: string; children: ReactNode }) => ReactNode
}) {
  return (
    <li className="min-w-0">
      {render({
        className: cn(
          'page-hero-stat flex h-full flex-col justify-between gap-1 rounded-inner px-3 py-2',
          'outline-none transition-colors focus-visible:ring-2 focus-visible:ring-ring motion-reduce:transition-none',
        ),
        children: (
          <>
            <span className="flex items-start justify-between gap-2 text-xs text-muted-foreground">
              <span className="min-w-0">{label}</span>
              <span
                aria-hidden="true"
                className="text-tone-accent [&_svg]:size-5"
              >
                {icon}
              </span>
            </span>
            <span className="text-lg leading-tight font-semibold tabular-nums">
              {value}
            </span>
          </>
        ),
      })}
    </li>
  )
}
