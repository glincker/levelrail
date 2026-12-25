import { useLayoutEffect, useRef, useState, type ElementType } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from '@/components/ui/popover'
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/tooltip'
import { useCopyToClipboard } from '@/hooks/useCopyToClipboard'
import { cn } from '@/lib/utils'

function isCoarsePointer(): boolean {
  return (
    typeof window.matchMedia === 'function' &&
    window.matchMedia('(pointer: coarse)').matches
  )
}

// Full string stays in the DOM (so the accessible name is complete); CSS
// clips it. Only a clipped value gets a tab stop and a way to read it.
export function TruncatedText({
  text,
  as: Tag = 'span',
  className,
  tagProps,
}: {
  text: string
  as?: ElementType
  className?: string
  // Passes link or button props (to, params, onClick) through to the tag.
  tagProps?: Record<string, unknown>
}) {
  const { t } = useTranslation('common')
  const ref = useRef<HTMLElement>(null)
  const [clipped, setClipped] = useState(false)
  const { copied, copy } = useCopyToClipboard()

  useLayoutEffect(() => {
    const el = ref.current
    if (!el) return
    const measure = () => {
      setClipped(
        el.scrollWidth > el.clientWidth || el.scrollHeight > el.clientHeight,
      )
    }
    measure()
    if (typeof ResizeObserver === 'undefined') return
    const ro = new ResizeObserver(measure)
    ro.observe(el)
    return () => {
      ro.disconnect()
    }
  }, [text])

  const base = cn('block min-w-0 max-w-full truncate', className)
  if (!clipped) {
    return (
      <Tag ref={ref} className={base} {...tagProps}>
        {text}
      </Tag>
    )
  }
  const clippedClass = cn(
    base,
    'rounded-sm focus-visible:ring-2 focus-visible:ring-ring/60 focus-visible:outline-none',
  )
  if (isCoarsePointer()) {
    return (
      <Popover>
        <PopoverTrigger
          render={
            <Tag
              ref={ref}
              className={cn(clippedClass, 'max-sm:min-h-8')}
              {...tagProps}
            />
          }
          tabIndex={0}
        >
          {text}
        </PopoverTrigger>
        <PopoverContent scrim={false} className="w-auto max-w-xs">
          <p className="text-sm break-all">{text}</p>
          <Button
            type="button"
            size="sm"
            variant="outline"
            className="max-sm:h-8"
            onClick={() => {
              copy(text)
            }}
          >
            {copied ? t('actions.copied') : t('actions.copy')}
          </Button>
        </PopoverContent>
      </Popover>
    )
  }
  return (
    <Tooltip>
      <TooltipTrigger
        render={<Tag ref={ref} className={clippedClass} {...tagProps} />}
        tabIndex={0}
      >
        {text}
      </TooltipTrigger>
      <TooltipContent className="break-all">{text}</TooltipContent>
    </Tooltip>
  )
}

// ref: c8eb756a79e9
