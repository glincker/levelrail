import { Component, type ReactNode } from 'react'
import { Link, useRouter, useRouterState } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { ArrowRightGlassIcon } from '@thesvg/ui-react'
import { useExperimentalFeatures } from '@/hooks/useExperimental'
import { isFeatureVisible, type ExperimentalFeature } from '@/lib/experimental'
import { relatedLinksFor } from '@/lib/relatedLinks'
import { cn } from '@/lib/utils'

// Only gated entries read the feature list, so other pages need no query.
function Gated({
  feature,
  children,
}: {
  feature: ExperimentalFeature
  children: ReactNode
}) {
  const enabled = useExperimentalFeatures()
  return isFeatureVisible(feature, enabled) ? children : null
}

function RelatedLinksInner({ className }: { className?: string }) {
  const { t } = useTranslation('relatedLinks')
  const routeId = useRouterState({
    select: (s) => s.matches[s.matches.length - 1]?.routeId ?? '',
  })
  const entries = relatedLinksFor(routeId)
  if (entries.length === 0) return null
  return (
    <nav aria-label={t('label')} className={className}>
      <ul className="flex flex-wrap items-center gap-x-4 gap-y-1 text-sm">
        <li className="text-xs font-medium text-muted-foreground">
          {t('heading')}
        </li>
        {entries.map((e) => {
          const item = (
            <li key={`${e.to}-${e.labelKey}`}>
              <Link
                to={e.to}
                params={e.inheritParams ? true : undefined}
                className={cn(
                  'inline-flex items-center gap-1 rounded-sm text-primary underline-offset-4 outline-none hover:underline focus-visible:ring-2 focus-visible:ring-ring',
                )}
              >
                {t(`links.${e.labelKey}`)}
                <ArrowRightGlassIcon size="1.2em" aria-hidden="true" />
              </Link>
            </li>
          )
          return e.feature ? (
            <Gated key={`${e.to}-${e.labelKey}`} feature={e.feature}>
              {item}
            </Gated>
          ) : (
            item
          )
        })}
      </ul>
    </nav>
  )
}

// Pages rendered outside a router (tests, previews) simply have no links.
function RouterGate({ className }: { className?: string }) {
  const router = useRouter({ warn: false })
  return router ? <RelatedLinksInner className={className} /> : null
}

/** RelatedLinks renders the cross-links for the current route, or nothing when the map has none. */
export function RelatedLinks({ className }: { className?: string }) {
  return (
    <QuietBoundary>
      <RouterGate className={className} />
    </QuietBoundary>
  )
}

// Links are a convenience: a partial router (for example a mocked one) must not break the page.
class QuietBoundary extends Component<
  { children: ReactNode },
  { failed: boolean }
> {
  state = { failed: false }
  static getDerivedStateFromError() {
    return { failed: true }
  }
  render() {
    return this.state.failed ? null : this.props.children
  }
}
