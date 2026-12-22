import { useTranslation } from 'react-i18next'
import {
  CloudGlassIcon,
  ExternalLinkGlassIcon,
  GlobeGlassIcon,
} from '@thesvg/ui-react'
import { BrandIcon, isBrandIconName } from '@/components/BrandIcon'
import { TruncatedText } from '@/components/ui/TruncatedText'
import type { ProviderCatalogEntry } from '@/lib/nodeProviders/catalog'
import { nodeProviderEntry } from '@/lib/nodeProviders/registry'
import { nodeProviderBrand } from '@/lib/providerBrands'
import { useProviderCatalog } from '@/queries/providerCatalog'

const LINK_CLASS =
  'group/link inline-flex min-h-8 min-w-0 max-w-full items-center gap-2 rounded-(--glinr-radius-control) border border-border bg-background px-2 py-1 text-left text-xs transition-colors hover:border-(--glinr-accent-solid) hover:bg-(--glinr-accent-soft) focus-visible:ring-2 focus-visible:ring-(--glinr-accent-ring) focus-visible:outline-none motion-reduce:transition-none'

// Only the hostname is shown, never path or query, so a long signed URL cannot leak into the UI.
function hostOf(href: string): string {
  try {
    return new URL(href).hostname
  } catch {
    return ''
  }
}

function ProviderLink({
  href,
  label,
  ariaLabel,
  brand,
  newTab,
}: {
  href: string
  label: string
  ariaLabel: string
  brand: string
  newTab: string
}) {
  const host = hostOf(href)
  return (
    <a
      href={href}
      target="_blank"
      rel="noopener noreferrer"
      aria-label={ariaLabel}
      title={newTab}
      className={LINK_CLASS}
    >
      <span
        aria-hidden="true"
        className="grid size-5 shrink-0 place-items-center"
      >
        {isBrandIconName(brand) ? (
          <BrandIcon name={brand} className="size-4" />
        ) : (
          <GlobeGlassIcon className="size-4 text-muted-foreground" />
        )}
      </span>
      <span className="min-w-0 leading-tight">
        <span className="block font-medium text-foreground">
          <TruncatedText text={label} />
        </span>
        {host ? (
          <span className="block text-muted-foreground">
            <TruncatedText text={host} />
          </span>
        ) : null}
      </span>
      <ExternalLinkGlassIcon
        size="1.1em"
        aria-hidden="true"
        className="shrink-0 text-muted-foreground group-hover/link:text-foreground"
      />
    </a>
  )
}

// Shared intro for every provider credential modal: names and logos come from the registry,
// everything else from the API, with one registry fallback line for built ins.
export function ProviderModalHeader({
  providerId,
  entry,
}: {
  providerId: string
  entry?: ProviderCatalogEntry
}) {
  const { t } = useTranslation('extensions')
  const catalog = useProviderCatalog().data
  const found = entry ?? catalog?.find((e) => e.id === providerId)
  const registry = nodeProviderEntry(providerId)
  const name = found?.name && found.name !== providerId ? found.name : ''
  const label = name || registry?.label || found?.name || providerId
  const summary =
    found?.summary || (registry?.summaryKey ? t(registry.summaryKey) : '')
  const brand = nodeProviderBrand(providerId) || found?.logo || ''
  const docs = found?.links.docsHome ?? ''
  const consoleUrl = found?.links.consoleHome ?? ''
  const scopes = found?.scopes ?? []

  return (
    <section
      aria-label={t('intro.label', { name: label })}
      className="space-y-2.5 rounded-(--glinr-radius-card) border border-foreground/10 bg-foreground/4 p-3"
    >
      <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
        <span
          aria-hidden="true"
          className="grid size-9 shrink-0 place-items-center rounded-(--glinr-radius-control) bg-background ring-1 ring-(--glinr-accent-solid)/40"
        >
          {isBrandIconName(brand) ? (
            <BrandIcon name={brand} className="size-5" />
          ) : (
            <CloudGlassIcon className="size-5" />
          )}
        </span>
        <div className="min-w-0 flex-1 basis-40">
          <p className="text-sm font-semibold">
            <TruncatedText text={label} />
          </p>
          {summary ? (
            <p className="text-xs text-muted-foreground">
              <TruncatedText text={summary} />
            </p>
          ) : null}
        </div>
      </div>
      {docs || consoleUrl ? (
        <div className="flex flex-wrap gap-2">
          {docs ? (
            <ProviderLink
              href={docs}
              brand={brand}
              newTab={t('intro.newTab')}
              label={t('intro.docsLabel', { name: label })}
              ariaLabel={t('intro.docsFor', { name: label })}
            />
          ) : null}
          {consoleUrl ? (
            <ProviderLink
              href={consoleUrl}
              brand={brand}
              newTab={t('intro.newTab')}
              label={t('intro.consoleLabel', { name: label })}
              ariaLabel={t('intro.consoleFor', { name: label })}
            />
          ) : null}
        </div>
      ) : null}
      {scopes.length > 0 ? (
        <div className="flex flex-wrap items-center gap-1.5">
          <span className="text-xs text-muted-foreground">
            {t('intro.scopes')}
          </span>
          <ul className="flex min-w-0 flex-wrap gap-1">
            {scopes.map((s) => (
              <li
                key={s}
                className="min-w-0 max-w-full rounded-full bg-(--glinr-accent-soft) px-2 py-0.5 font-mono text-xs text-(--glinr-accent-fg)"
              >
                <TruncatedText text={s} />
              </li>
            ))}
          </ul>
        </div>
      ) : null}
    </section>
  )
}

// ref: 7fe3e5d6ee8c
