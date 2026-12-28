import { Summary } from '@/components/ui/summary'
import { useState, type FormEvent } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { RebuildAffectedDialog } from '@/components/security/RebuildAffectedDialog'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Pagination } from '@/components/ui/pagination'
import {
  supplyChainSearchQueryOptions,
  type SupplyChainSearchResult,
  type SupplyChainSearchTerm,
} from '@/queries/supplyChainSearch'

const PAGE_SIZE = Number(import.meta.env.VITE_PACKAGE_SEARCH_PAGE_SIZE) || 50
const IDS_SHOWN = 3

function AdvisoryIds({ ids }: { ids: string[] }) {
  const { t } = useTranslation('packageSearch')
  const [all, setAll] = useState(false)
  const hidden = ids.length - IDS_SHOWN
  return (
    <>
      <span className="break-words">
        {(all ? ids : ids.slice(0, IDS_SHOWN)).join(', ') || '-'}
      </span>
      {hidden > 0 ? (
        <Button
          type="button"
          variant="link"
          size="xs"
          aria-expanded={all}
          aria-label={all ? undefined : t('moreIds', { total: hidden })}
          onClick={() => setAll(!all)}
        >
          {all ? t('fewerIds') : `+${hidden}`}
        </Button>
      ) : null}
    </>
  )
}

function Results({ result }: { result: SupplyChainSearchResult }) {
  const { t } = useTranslation('packageSearch')
  const { coverage, matches } = result
  const hidden = coverage.unsearched_total - coverage.unsearched.length
  const [page, setPage] = useState(1)
  const pageCount = Math.max(1, Math.ceil(matches.length / PAGE_SIZE))
  const current = Math.min(page, pageCount)
  const rows = matches.slice((current - 1) * PAGE_SIZE, current * PAGE_SIZE)
  // Only apps with a known fix can gain anything from a rebuild.
  const fixable = [
    ...new Set(
      matches.filter((m) => m.fixed_versions.length > 0).map((m) => m.app),
    ),
  ]
  return (
    <div className="space-y-2 text-sm">
      {matches.length === 0 ? null : (
        <div className="overflow-x-auto">
          <table className="w-full text-left">
            <thead className="text-muted-foreground">
              <tr>
                {(['app', 'package', 'installed', 'fixed', 'ids'] as const).map(
                  (c) => (
                    <th key={c} scope="col" className="py-1 pr-4 font-medium">
                      {t(`columns.${c}`)}
                    </th>
                  ),
                )}
              </tr>
            </thead>
            <tbody>
              {rows.map((m) => (
                <tr
                  key={`${m.app}/${m.package ?? ''}/${m.version ?? ''}/${m.type ?? ''}`}
                  className="border-t border-border"
                >
                  <td className="py-1 pr-4">
                    <Link
                      to="/apps/$name"
                      params={{ name: m.app }}
                      className="underline"
                    >
                      {m.app}
                    </Link>
                  </td>
                  <td className="py-1 pr-4 break-all">{m.package ?? '-'}</td>
                  <td className="py-1 pr-4">{m.version ?? '-'}</td>
                  <td className="py-1 pr-4">
                    {m.fixed_versions.join(', ') || t('unknownFix')}
                  </td>
                  <td className="py-1 pr-4">
                    <AdvisoryIds ids={m.advisories.map((a) => a.id)} />
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      {fixable.length > 0 ? <RebuildAffectedDialog apps={fixable} /> : null}
      {pageCount > 1 ? (
        <Pagination
          page={current}
          pageCount={pageCount}
          onPageChange={setPage}
        />
      ) : null}
      {result.truncated ? (
        <p>{t('truncated', { limit: result.limit })}</p>
      ) : null}
      <p className="text-muted-foreground">
        {t('coverage', {
          searched: coverage.searched_apps,
          running: coverage.running_apps,
        })}
      </p>
      {coverage.unsearched.length > 0 ? (
        <details>
          <Summary className="text-muted-foreground">
            {t('unsearched', { total: coverage.unsearched_total })}
          </Summary>
          <ul className="mt-1 space-y-0.5">
            {coverage.unsearched.map((u) => (
              <li key={u.app}>
                {u.app}: {t(`reasons.${u.reason}`)}
              </li>
            ))}
          </ul>
          {hidden > 0 ? <p>{t('more', { total: hidden })}</p> : null}
        </details>
      ) : null}
    </div>
  )
}

// FleetPackageSearch answers which running apps ship a package or advisory.
export function FleetPackageSearch() {
  const { t } = useTranslation('packageSearch')
  const [q, setQ] = useState('')
  const [version, setVersion] = useState('')
  const [term, setTerm] = useState<SupplyChainSearchTerm | null>(null)
  const search = useQuery(supplyChainSearchQueryOptions(term))

  function submit(e: FormEvent) {
    e.preventDefault()
    const next = { q: q.trim(), version: version.trim() }
    if (next.q === '') return
    // An unchanged term keeps the same query key, so ask again explicitly.
    if (term?.q === next.q && term.version === next.version) {
      void search.refetch()
    } else {
      setTerm(next)
    }
  }

  const found =
    search.data && !search.isFetching && !search.isError
      ? search.data.matches.length
      : null

  return (
    <section className="space-y-3" aria-labelledby="package-search-title">
      <div>
        <h2 id="package-search-title" className="text-base font-medium">
          {t('title')}
        </h2>
        <p className="text-sm text-muted-foreground">{t('description')}</p>
      </div>
      <form className="flex flex-wrap items-end gap-3" onSubmit={submit}>
        <div className="flex flex-col gap-1">
          <Label htmlFor="package-search-q">{t('term')}</Label>
          <Input
            id="package-search-q"
            className="w-72 max-w-full"
            value={q}
            maxLength={200}
            onChange={(e) => setQ(e.target.value)}
          />
        </div>
        <div className="flex flex-col gap-1">
          <Label htmlFor="package-search-version">{t('version')}</Label>
          <Input
            id="package-search-version"
            className="w-36"
            value={version}
            maxLength={200}
            onChange={(e) => setVersion(e.target.value)}
          />
        </div>
        <Button type="submit" disabled={q.trim() === '' || search.isFetching}>
          {search.isFetching ? t('pending') : t('action')}
        </Button>
      </form>
      <p role="status" className="text-sm empty:sr-only">
        {found === null
          ? null
          : found === 0
            ? t('none')
            : t('count', { total: found })}
      </p>
      {search.isError ? (
        <p role="alert" className="text-sm text-destructive">
          {search.error.message}
        </p>
      ) : search.data ? (
        <Results key={JSON.stringify(term)} result={search.data} />
      ) : null}
    </section>
  )
}

// ref: 0c64ccafa64f
