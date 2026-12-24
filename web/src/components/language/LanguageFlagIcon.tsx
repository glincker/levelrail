import { GlobeGlassIcon } from '@thesvg/ui-react'
import { cn } from '@/lib/utils'
import { languageFlag } from '../../lib/languageFlags'

/** LanguageFlagIcon is decorative (the text label always carries the meaning), so the image has empty alt. */
export function LanguageFlagIcon({
  code,
  className,
}: {
  code: string
  className?: string
}) {
  const entry = languageFlag(code)
  if (!entry) return <GlobeGlassIcon size="1.4em" aria-hidden="true" />
  return (
    <img
      src={entry.flag}
      alt=""
      aria-hidden="true"
      draggable={false}
      className={cn('size-5 shrink-0 rounded-full', className)}
    />
  )
}
