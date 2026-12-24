import { useEffect, useRef, useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { CompactBannerContext } from '@/components/ui/banner-compact'
import { cn } from '@/lib/utils'

/** On phones only the first banner shows; children come most urgent first. */
export function BannerStack({ children }: Readonly<{ children: ReactNode }>) {
  const { t } = useTranslation('common', { useSuspense: false })
  const ref = useRef<HTMLDivElement>(null)
  const [count, setCount] = useState(0)
  const [expanded, setExpanded] = useState(false)

  // Each banner decides on its own whether to render, so count what landed.
  useEffect(() => {
    const el = ref.current
    if (!el) return
    const update = () => {
      setCount(el.childElementCount)
    }
    update()
    const observer = new MutationObserver(update)
    observer.observe(el, { childList: true })
    return () => {
      observer.disconnect()
    }
  }, [])

  return (
    <div className="flex shrink-0 flex-col">
      <div
        ref={ref}
        className={cn(
          'flex flex-col',
          !expanded && 'max-sm:[&>*:nth-child(n+2)]:hidden',
        )}
      >
        <CompactBannerContext value={true}>{children}</CompactBannerContext>
      </div>
      {count > 1 ? (
        <Button
          type="button"
          variant="ghost"
          size="sm"
          className="self-center text-muted-foreground sm:hidden"
          aria-expanded={expanded}
          onClick={() => {
            setExpanded((v) => !v)
          }}
        >
          {expanded
            ? t('shell.banner.fewer')
            : t('shell.banner.more', { count: count - 1 })}
        </Button>
      ) : null}
    </div>
  )
}
