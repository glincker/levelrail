import {
  CircleQuestionMarkGlassIcon,
  ExternalLinkGlassIcon,
} from '@thesvg/ui-react'
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/tooltip'
import { buttonVariants } from '@/components/ui/button'
import { cn } from '@/lib/utils'
import { useBrand } from '../hooks/useBrand'
import { splitHash } from '../lib/docsPaths'
import docsPathIndex from 'virtual:docs-path-index'

interface HelpLinkProps {
  /**
   * Path relative to a docs site root, e.g. "/troubleshooting" or
   * "/security#fresh-box-hardening-checklist". Must point at a real
   * page; never invent one.
   */
  path: string
  /** Accessible name, also the tooltip text (icon variant) or link text (inline variant). */
  label: string
  /** "icon": compact question-mark button with a tooltip. "inline": visible text link. */
  variant?: 'icon' | 'inline'
  className?: string
  /** Icon variant only: also show the label as visible text below the sm breakpoint. */
  labelOnMobile?: boolean
  /** Keeps the page open, for flows that would lose their place. */
  newTab?: boolean
}

interface ResolvedHelpLink {
  href: string
  external: boolean
}

// Prefers the bundled in-app page (works offline, no brand.DocsURL
// needed) and only falls back to the hosted docs site when this path
// isn't bundled under /docs. Returns null when neither exists, so this
// never renders a link with nothing real behind it.
function resolveHelpLink(
  path: string,
  docsUrl: string,
): ResolvedHelpLink | null {
  const rooted = path.startsWith('/') ? path : `/${path}`
  const [basePath, hash] = splitHash(rooted)

  if (docsPathIndex.has(basePath)) {
    return { href: `/help${basePath}${hash}`, external: false }
  }
  if (docsUrl) {
    return { href: `${docsUrl.replace(/\/+$/, '')}${rooted}`, external: true }
  }
  return null
}

// Reusable contextual-help affordance: links to the bundled in-app /help
// page when one exists for this path, otherwise to this instance's
// hosted docs (brand.DocsURL, configurable per APP_BRAND_DOCS_URL, never
// a hardcoded domain), otherwise renders nothing.
export function HelpLink({
  path,
  label,
  variant = 'icon',
  className,
  labelOnMobile = false,
  newTab = false,
}: HelpLinkProps) {
  const brand = useBrand()
  const resolved = resolveHelpLink(path, brand.DocsURL)
  if (!resolved) return null
  const { href, external } = resolved
  const externalProps =
    external || newTab ? { target: '_blank', rel: 'noreferrer' } : {}

  if (variant === 'inline') {
    return (
      <a
        href={href}
        {...externalProps}
        className={cn(
          'inline-flex items-center gap-1 text-sm text-primary underline underline-offset-4 hover:no-underline',
          className,
        )}
      >
        {label}
        {external ? <ExternalLinkGlassIcon className="size-5" /> : null}
      </a>
    )
  }

  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <a
            href={href}
            {...externalProps}
            aria-label={label}
            data-slot="help-link"
            className={cn(
              buttonVariants({ variant: 'ghost', size: 'icon' }),
              'size-9 text-foreground/70 hover:text-foreground [&_svg]:size-6',
              labelOnMobile && 'max-sm:w-auto max-sm:gap-1.5 max-sm:px-2',
              className,
            )}
          >
            <CircleQuestionMarkGlassIcon size="1.4em" />
            {labelOnMobile ? (
              <span className="text-xs sm:sr-only">{label}</span>
            ) : null}
          </a>
        }
      />
      <TooltipContent>{label}</TooltipContent>
    </Tooltip>
  )
}
