import { useMemo, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link, useNavigate } from '@tanstack/react-router'
import { SearchGlassIcon } from '@thesvg/ui-react'
import { useTranslation } from 'react-i18next'
import { Input } from '@/components/ui/input'
import { loadDocsSearchBodies } from '../lib/docsManifestLoader'
import { searchDocsGrouped } from '../lib/docsSearch'
import type { DocsManifest } from '../types/docs'

const MAX_PAGES = 20
const MAX_HEADINGS = 2

// Word-level search over titles, headings and body text (docsSearch.ts),
// title matches first. Takes the manifest as a prop so this component never
// pulls it into whichever chunk imports it.
export function HelpSearchBox({ manifest }: { manifest: DocsManifest }) {
  const { t } = useTranslation('help')
  const [query, setQuery] = useState('')
  const active = query.trim().length > 0
  const navigate = useNavigate()
  // Search text is a separate lazy chunk, fetched on the first keystroke.
  const bodies = useQuery({
    queryKey: ['help', 'docs-search-bodies'],
    queryFn: loadDocsSearchBodies,
    enabled: active,
    staleTime: Infinity,
  })
  const results = useMemo(
    () =>
      searchDocsGrouped(
        manifest,
        query,
        { pages: MAX_PAGES, headings: MAX_HEADINGS },
        bodies.data,
        { includeUnpublished: true },
      ),
    [query, manifest, bodies.data],
  )

  return (
    <div className="relative">
      <SearchGlassIcon className="pointer-events-none absolute top-2.5 left-2.5 size-5 text-muted-foreground" />
      <Input
        value={query}
        onChange={(event) => {
          setQuery(event.target.value)
        }}
        onKeyDown={(event) => {
          if (event.key === 'Escape') setQuery('')
          const first = results[0]
          if (event.key !== 'Enter' || !active || !first) return
          setQuery('')
          void navigate({
            to: '/help/$',
            params: { _splat: first.path.slice(1) },
          })
        }}
        placeholder={t('search.placeholder')}
        className="pl-8"
        aria-label={t('search.label')}
      />
      {active ? (
        <div
          role="status"
          className="absolute top-full right-0 left-0 z-20 mt-1 max-h-80 overflow-y-auto rounded-lg border border-border bg-popover p-1 shadow-md"
        >
          {results.length === 0 && bodies.isPending ? null : results.length ===
            0 ? (
            <p className="px-2 py-3 text-sm text-muted-foreground">
              {t('search.empty', { query: query.trim() })}
            </p>
          ) : (
            results.map((result) => (
              <div key={result.path} className="rounded-md px-2 py-1.5">
                <Link
                  to="/help/$"
                  params={{ _splat: result.path.slice(1) }}
                  onClick={() => {
                    setQuery('')
                  }}
                  className="block text-sm text-foreground hover:underline"
                >
                  {result.title}
                </Link>
                {result.headings.map((heading) => (
                  <Link
                    key={heading.id}
                    to="/help/$"
                    params={{ _splat: result.path.slice(1) }}
                    hash={heading.id}
                    onClick={() => {
                      setQuery('')
                    }}
                    className="block pl-3 text-sm text-muted-foreground hover:underline"
                  >
                    &rsaquo; {heading.text}
                  </Link>
                ))}
              </div>
            ))
          )}
        </div>
      ) : null}
    </div>
  )
}
