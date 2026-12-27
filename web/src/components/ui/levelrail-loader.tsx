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

// Match the three tiers of the startup mark in index.html.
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
        className="lr-stack size-full"
        viewBox="0 0 256 256"
        aria-hidden="true"
      >
        <g>
          <rect
            x="10"
            y="174"
            width="236"
            height="68"
            rx="22"
            className="fill-(--lr-mark-shade)"
          />
          <rect
            x="10"
            y="162"
            width="236"
            height="68"
            rx="22"
            className="fill-(--lr-mark-low)"
          />
        </g>
        <g>
          <rect
            x="42"
            y="103"
            width="172"
            height="68"
            rx="22"
            className="fill-(--lr-mark-shade)"
          />
          <rect
            x="42"
            y="91"
            width="172"
            height="68"
            rx="22"
            className="fill-(--lr-mark-mid)"
          />
        </g>
        <g>
          <rect
            x="75"
            y="32"
            width="106"
            height="68"
            rx="22"
            className="fill-(--lr-mark-shade)"
          />
          <rect
            x="75"
            y="20"
            width="106"
            height="68"
            rx="22"
            className="fill-(--lr-mark-top)"
          />
        </g>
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
