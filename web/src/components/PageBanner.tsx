import type { ReactNode } from 'react'
import { EmptyArt } from '@/components/ui/empty-art'
import { cn } from '@/lib/utils'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { useRegisterPageTitle } from './shell/pageTitleStore'

export type PageBannerSize = 'hero' | 'compact'

// Keys carry their namespace prefix (e.g. "functions:banner.title").
// The banner is the page header: it registers the title and renders the h1.
function namespaceOf(key: string): string {
  const i = key.indexOf(':')
  return i > 0 ? key.slice(0, i) : 'common'
}

export function PageBanner({
  icon,
  art: artSrc,
  titleKey,
  titleText,
  descriptionKey,
  descriptionText,
  action,
  size = 'hero',
  className,
}: {
  icon?: ReactNode
  /** Static artwork replaces the large icon on first-run banners. */
  art?: string
  titleKey: string
  titleText?: string
  descriptionKey: string
  descriptionText?: string
  action?: ReactNode
  illustration?: ReactNode
  size?: PageBannerSize
  className?: string
}) {
  // Loading each key's namespace here: a page whose other components never ask for it would show the raw key.
  const tTitle = useUntypedNamespaceT(namespaceOf(titleKey))
  const tDescription = useUntypedNamespaceT(namespaceOf(descriptionKey))
  const title = titleText ?? tTitle(titleKey, { defaultValue: titleKey })
  const description =
    descriptionText ??
    tDescription(descriptionKey, { defaultValue: descriptionKey })
  useRegisterPageTitle(title)
  const compact = size === 'compact'
  // Art is reserved for the hero size; compact is a plain title row.
  const showHeroArt = !compact && artSrc
  const showIcon = !compact && !showHeroArt && Boolean(icon)

  // The icon keeps its true shape: depth comes from a rim light, contact and cast shadows and a floor shadow, never a perspective warp.
  const iconArt = showIcon ? (
    <div
      aria-hidden="true"
      className={cn(
        'pointer-events-none absolute z-[5] hidden -translate-y-1/2 sm:block motion-safe:animate-in motion-safe:fade-in-0 motion-safe:zoom-in-90 motion-safe:duration-500',
        'top-1/2 left-5 size-14',
      )}
    >
      <div
        className={cn(
          'absolute inset-0 [&_svg]:size-full [&_svg]:text-(--banner-icon)!',
          'drop-shadow-[0_1px_1px_rgba(0,0,0,0.25)] drop-shadow-[0_6px_8px_rgba(0,0,0,0.18)]',
        )}
      >
        {icon}
      </div>
    </div>
  ) : null

  return (
    <header
      data-testid={compact ? 'page-banner-compact' : 'page-banner-full'}
      className={cn(
        'relative isolate flex flex-col items-stretch overflow-hidden sm:flex-row sm:flex-wrap',
        compact
          ? 'rounded-xl bg-card shadow-(--glinr-elev-1)'
          : 'rounded-2xl border border-border bg-card sm:flex-nowrap sm:items-center',
        showHeroArt && 'sm:flex-wrap',
        className,
      )}
    >
      {showHeroArt ? (
        <div aria-hidden="true" className="hidden shrink-0 pl-3 sm:block">
          <EmptyArt src={artSrc} className="size-24" />
        </div>
      ) : (
        iconArt
      )}
      <div
        className={cn(
          'z-10 flex min-w-0 flex-1 gap-x-3',
          compact
            ? 'min-h-16 flex-wrap items-center px-4 py-2.5'
            : 'min-h-20 flex-col justify-center gap-y-1 px-5 py-4',
          showIcon && 'sm:pl-24',
          showHeroArt && 'sm:basis-80 sm:pl-2',
        )}
      >
        <div
          className={cn(
            'flex min-w-0 items-center gap-3',
            compact && 'flex-1 basis-64',
          )}
        >
          {compact && icon ? (
            <span
              aria-hidden="true"
              className="grid size-8 shrink-0 place-items-center text-foreground/80 [&_svg]:size-7"
            >
              {icon}
            </span>
          ) : null}
          <div className="min-w-0">
            <h1
              className={cn(
                'font-(family-name:--font-display) font-light tracking-[-0.03em] leading-[1.08] text-foreground',
                'text-xl',
              )}
            >
              {title}
            </h1>
            {compact ? (
              <p className="text-sm text-pretty break-words text-muted-foreground">
                {description}
              </p>
            ) : null}
          </div>
        </div>
        {compact ? null : (
          <p
            className={cn(
              'max-w-prose text-sm text-muted-foreground',
              !showHeroArt && 'line-clamp-2',
            )}
          >
            {description}
          </p>
        )}
      </div>
      {action ? (
        <div
          className={cn(
            'z-10 flex shrink-0 flex-wrap items-center gap-2 px-4 pb-4 sm:ml-auto sm:justify-end sm:self-center sm:px-5 sm:py-4',
            showHeroArt && 'min-w-0 max-w-full sm:pt-0 lg:pt-4',
          )}
        >
          {action}
        </div>
      ) : null}
    </header>
  )
}
