import { MonitorGlassIcon } from '@thesvg/ui-react'
import { cn } from '@/lib/utils'
import { usePlatformText } from './usePlatformText'
import { BrandIcon, type BrandIconName } from './BrandIcon'
import type { Platform, PlatformOS } from '../lib/clientPlatform'

const LOGOS: Readonly<Record<PlatformOS, BrandIconName | null>> = {
  mac: 'apple',
  ios: 'apple',
  windows: 'windows',
  linux: 'linux',
  android: 'android',
  unknown: null,
}

/** PlatformMark is the OS logo, or a neutral device icon when unknown. Decorative: pair it with text. */
export function PlatformMark({
  os,
  className,
}: {
  os: PlatformOS
  className?: string
}) {
  const logo = LOGOS[os]
  return (
    <span
      aria-hidden="true"
      data-platform={os}
      className={cn(
        'inline-flex size-5 shrink-0 items-center justify-center',
        className,
      )}
    >
      {logo ? (
        <BrandIcon name={logo} className="size-full" />
      ) : (
        <MonitorGlassIcon className="size-full" />
      )}
    </span>
  )
}

export function PlatformLine({
  platform,
  className,
}: {
  platform: Platform
  className?: string
}) {
  const text = usePlatformText()
  return (
    <span className={cn('inline-flex items-center gap-1.5', className)}>
      <PlatformMark os={platform.os} className="size-4" />
      {text(platform)}
    </span>
  )
}

// ref: a26bdee3de58
