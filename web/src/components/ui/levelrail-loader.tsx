import type * as React from 'react'
import { useTranslation } from 'react-i18next'

import '@/styles/material.css'
import { cn } from '@/lib/utils'

export type LoaderSize = 'inline' | 'row' | 'page'

// 16px for buttons and badges, 24px for rows, 56px for page and modal waits.
const SIZE: Record<LoaderSize, string> = {
  inline: 'size-4',
  row: 'size-6',
  page: 'size-14',
}

type Props = {
  size?: LoaderSize
  /** Hide from assistive tech when the host element already says it is busy. */
  decorative?: boolean
  className?: string
}

// The brand loader: a level vial with a bubble that slides and settles, replacing every spinning ring.
export function LevelrailLoader({
  size = 'row',
  decorative = false,
  className,
}: Props) {
  const { t } = useTranslation('common')
  const a11y = decorative
    ? ({ 'aria-hidden': true } as const)
    : ({
        role: 'status',
        'aria-live': 'polite',
        'aria-label': t('loader.label'),
      } as const)
  return (
    <span
      data-slot="levelrail-loader"
      data-size={size}
      className={cn(
        'inline-flex shrink-0 items-center justify-center align-middle text-current',
        SIZE[size],
        className,
      )}
      {...a11y}
    >
      <svg
        viewBox="0 0 24 24"
        aria-hidden="true"
        className="size-full overflow-visible"
        fill="none"
      >
        <rect
          x="1.5"
          y="7"
          width="21"
          height="10"
          rx="5"
          className="stroke-current"
          strokeWidth="2"
          opacity={size === 'inline' ? 0.9 : 0.6}
        />
        <g className="lr-loader-ticks stroke-current" strokeWidth="2">
          <path
            d="M9.6 3v2.5M14.4 3v2.5M9.6 18.5V21M14.4 18.5V21"
            strokeLinecap="round"
          />
        </g>
        <circle
          cx="12"
          cy="12"
          r="3.2"
          className={cn(
            'lr-loader-bubble',
            size === 'inline' ? 'fill-current' : 'fill-(--glinr-accent-solid)',
          )}
        />
      </svg>
    </span>
  )
}

// ref: c3b940b2f38b

type GlyphProps = React.ComponentProps<'svg'> & { size?: string | number }

// Status glyph that becomes the brand loader while its class list carries the `lr-spin` marker.
export function SpinIcon({
  icon: Icon,
  className,
  size: _size,
  ...rest
}: GlyphProps & { icon: React.ComponentType<GlyphProps> }) {
  const classes = (className ?? '').split(/\s+/).filter(Boolean)
  if (!classes.includes('lr-spin')) {
    return <Icon className={className} size={_size} {...rest} />
  }
  const keep = classes.filter((c) => c !== 'lr-spin').join(' ')
  const px = /\bsize-(\d+(?:\.\d+)?)\b/.exec(keep)
  const small = px ? Number(px[1]) <= 5 : true
  return (
    <LevelrailLoader
      size={small ? 'inline' : 'row'}
      className={keep}
      decorative
    />
  )
}
