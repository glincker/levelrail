import { useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { GlobeGlassIcon, ServerGlassIcon } from '@thesvg/ui-react'
import { cn } from '@/lib/utils'
import { BrandIcon } from '../BrandIcon'

function prefersReducedMotion(): boolean {
  try {
    return window.matchMedia('(prefers-reduced-motion: reduce)').matches
  } catch {
    return true
  }
}

function Segment({ active, animate }: { active: boolean; animate: boolean }) {
  return (
    <svg
      aria-hidden="true"
      focusable="false"
      preserveAspectRatio="none"
      className={cn(
        'h-2 min-w-6 flex-1',
        active ? 'text-state-accent' : 'text-border',
      )}
    >
      <line
        x1="0"
        y1="4"
        x2="100%"
        y2="4"
        stroke="currentColor"
        strokeWidth={active ? 2 : 1.5}
        strokeLinecap="round"
        strokeDasharray={active ? '6 4' : '2 5'}
      >
        {active && animate ? (
          <animate
            attributeName="stroke-dashoffset"
            from="10"
            to="0"
            dur="1.2s"
            repeatCount="indefinite"
          />
        ) : null}
      </line>
    </svg>
  )
}

function Node({
  label,
  active,
  children,
}: {
  label: string
  active: boolean
  children: ReactNode
}) {
  return (
    <li className="flex items-center gap-1.5 text-xs">
      <span
        className={cn(
          'flex size-6 items-center justify-center rounded-full ring-1 ring-inset',
          active
            ? 'bg-state-accent/10 ring-state-accent/40'
            : 'bg-muted/50 ring-foreground/10 opacity-70',
        )}
      >
        {children}
      </span>
      <span className={active ? 'text-foreground' : 'text-muted-foreground'}>
        {label}
      </span>
    </li>
  )
}

// Thin track of how traffic arrives; filled segments mean a route is live.
export function AccessPathLine({
  live,
  edgeLive,
}: {
  live: boolean
  edgeLive: boolean
}) {
  const { t } = useTranslation('accessSetup')
  const [animate] = useState(() => !prefersReducedMotion())
  return (
    <ol
      aria-label={t('strip.pathLabel')}
      className="flex items-center gap-2 px-1 max-[719px]:hidden"
    >
      <Node label={t('strip.path.internet')} active={live}>
        <GlobeGlassIcon className="size-3.5" aria-hidden="true" />
      </Node>
      <Segment active={live} animate={animate} />
      <Node label={t('strip.path.edge')} active={edgeLive}>
        {edgeLive ? (
          <BrandIcon name="cloudflare" className="size-3.5" />
        ) : (
          <span className="size-1.5 rounded-full bg-muted-foreground/60" />
        )}
      </Node>
      <Segment active={live} animate={animate} />
      <Node label={t('strip.path.server')} active={live}>
        <ServerGlassIcon className="size-3.5" aria-hidden="true" />
      </Node>
      <Segment active={live} animate={animate} />
      <Node label={t('strip.path.app')} active={live}>
        <span
          className={cn(
            'size-1.5 rounded-sm',
            live ? 'bg-state-accent' : 'bg-muted-foreground/60',
          )}
        />
      </Node>
    </ol>
  )
}
