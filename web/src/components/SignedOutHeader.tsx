import type { ReactNode } from 'react'
import { useBrand } from '@/hooks/useBrand'
import { useHasStockWordmark } from '@/hooks/useHasStockWordmark'
import { BrandMarkGlyph } from './BrandMarkGlyph'
import { BrandWordmark } from './BrandWordmark'
import { EffectsToggle } from './EffectsToggle'
import { SignedOutThemeSelector } from './ThemeToggle'
import { HeaderLanguageSelect } from './language/HeaderLanguageSelect'

/** SignedOutHeader names the product and offers language, theme and effects, above any screen outside the dashboard. */
export function SignedOutHeader({
  title,
  actions,
}: {
  /** Page heading for screen readers, when the card has none of its own. */
  title?: string
  actions?: ReactNode
}) {
  const brand = useBrand()
  const stock = useHasStockWordmark()
  return (
    <header className="flex min-h-12 flex-wrap shrink-0 items-center justify-between gap-3 px-4 sm:px-6">
      <div className="flex min-w-0 items-center gap-2.5">
        {stock ? (
          <BrandWordmark width={100} height={35} />
        ) : (
          <>
            <span aria-hidden="true" className="size-8 shrink-0">
              <BrandMarkGlyph />
            </span>
            <span className="text-sm font-medium">
              {brand.ShortName || brand.Name}
            </span>
          </>
        )}
        {title ? <h1 className="sr-only">{title}</h1> : null}
      </div>
      <div className="ms-auto flex flex-wrap items-center gap-2">
        <HeaderLanguageSelect />
        <SignedOutThemeSelector />
        <EffectsToggle />
        {actions}
      </div>
    </header>
  )
}

// ref: 5254a2974db5
