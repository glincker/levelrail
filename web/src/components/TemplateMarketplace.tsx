import {
  Suspense,
  lazy,
  useEffect,
  useMemo,
  useRef,
  useState,
  type ReactNode,
} from 'react'
import { useTranslation } from 'react-i18next'
import {
  PackageGlassIcon,
  TriangleAlertGlassIcon,
  XGlassIcon,
} from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { EmptyState } from '@/components/ui/empty-state'
import { Skeleton } from '@/components/ui/skeleton'
import { useTemplateDensity } from '../hooks/useTemplateDensity'
import { useModeRanking } from '../hooks/useUiMode'
import { rankCategories, suggestTemplates } from '../lib/usage/templates'
import {
  ALL_CATEGORIES,
  STARTER_KITS_CATEGORY,
  countCategories,
  collectTags,
  filterTemplates,
  pinTemplates,
  sortTemplates,
  type TemplateFacets,
  type TemplateSort,
} from '../lib/templateCatalogView'
import {
  EMPTY_FILTER_STATE,
  activeFilterCount,
  countMemoryBuckets,
  filterByMemory,
  type MemoryBucket,
  type TemplateFilterState,
} from '../lib/templateFilterParams'
import {
  useServiceTemplates,
  type ServiceTemplateListItem,
} from '../queries/serviceTemplates'
import { useCustomTemplateItems } from '../hooks/useCustomTemplateItems'
import { useTemplateFavorites } from '../queries/templateFavorites'
import { TemplateCategoryRail } from './templates/TemplateCategoryRail'
import { TemplateFeaturedStrip } from './templates/TemplateFeaturedStrip'
import { TemplateGrid } from './templates/TemplateGrid'
import { TemplateToolbar } from './templates/TemplateToolbar'

const TemplateBatchInstallDialog = lazy(() =>
  import('./templates/TemplateBatchInstallDialog').then((m) => ({
    default: m.TemplateBatchInstallDialog,
  })),
)

function LoadingGrid() {
  return (
    <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-4">
      {Array.from({ length: 8 }).map((_, index) => (
        <Skeleton key={index} className="h-[216px] w-full rounded-xl" />
      ))}
    </div>
  )
}

/** TemplateMarketplace is the /templates browse page: starter-kit band, toolbar, category rail and virtualized catalog. */
export function TemplateMarketplace({
  onSelect,
  onDeployNow,
  deployingId,
  emptyAction,
  toolbarExtra,
  initialFilters = EMPTY_FILTER_STATE,
  onFiltersChange,
  projectId,
  onProjectChange,
}: {
  onSelect: (id: string) => void
  onDeployNow: (template: ServiceTemplateListItem) => void
  deployingId?: string
  /** Next step offered in empty states, e.g. the "New from a template" trigger. */
  emptyAction?: ReactNode
  toolbarExtra?: ReactNode
  /** Filter state seeded from the URL so a filtered link can be shared. */
  initialFilters?: TemplateFilterState
  onFiltersChange?: (state: TemplateFilterState) => void
  /** Project new installs are filed under; shared with the page's picker. */
  projectId: string | undefined
  onProjectChange: (projectId: string) => void
}) {
  const { t } = useTranslation('templates')
  const [search, setSearch] = useState(initialFilters.search)
  const [category, setCategory] = useState<string>(initialFilters.category)
  const [sort, setSort] = useState<TemplateSort>(initialFilters.sort)
  const [verifiedOnly, setVerifiedOnly] = useState(initialFilters.verifiedOnly)
  const [starredOnly, setStarredOnly] = useState(false)
  const [facets, setFacets] = useState<TemplateFacets>(initialFilters.facets)
  const [memory, setMemory] = useState<MemoryBucket | undefined>(
    initialFilters.memory,
  )
  const notify = useRef(onFiltersChange)
  useEffect(() => {
    notify.current = onFiltersChange
  })
  useEffect(() => {
    notify.current?.({ search, category, sort, verifiedOnly, facets, memory })
  }, [search, category, sort, verifiedOnly, facets, memory])
  const [density, setDensity] = useTemplateDensity()
  const [selecting, setSelecting] = useState(false)
  const [picked, setPicked] = useState<ReadonlySet<string>>(new Set())
  // Snapshot taken at open time, so a running install ignores later picks.
  const [batch, setBatch] = useState<ServiceTemplateListItem[] | null>(null)
  const [batchOpen, setBatchOpen] = useState(false)
  const togglePick = (id: string) => {
    setPicked((current) => {
      const next = new Set(current)
      if (!next.delete(id)) next.add(id)
      return next
    })
  }
  const stopSelecting = () => {
    setSelecting(false)
    setPicked(new Set())
  }
  const templatesQuery = useServiceTemplates()

  const customAsListItems = useCustomTemplateItems()
  const customTemplateIds = useMemo(
    () => new Set(customAsListItems.map((tpl) => tpl.id)),
    [customAsListItems],
  )
  const templates = useMemo(
    () => [...customAsListItems, ...(templatesQuery.data ?? [])],
    [customAsListItems, templatesQuery.data],
  )
  const allTags = useMemo(() => collectTags(templates), [templates])
  const ranking = useModeRanking()
  const categoryCounts = useMemo(
    () => rankCategories(countCategories(templates), ranking),
    [templates, ranking],
  )
  const added = useMemo(
    () => templates.filter((template) => template.new_in_version),
    [templates],
  )
  const suggested = useMemo(
    () => suggestTemplates(templates, ranking),
    [templates, ranking],
  )
  const { doc: pins } = useTemplateFavorites()
  const starred = useMemo(() => new Set(pins?.favorites ?? []), [pins])
  const starredCount = useMemo(
    () => templates.filter((tpl) => starred.has(tpl.id)).length,
    [templates, starred],
  )
  const visible = useMemo(() => {
    const sorted = sortTemplates(
      filterByMemory(
        filterTemplates(
          templates,
          search,
          category,
          verifiedOnly,
          facets,
        ).filter((tpl) => !starredOnly || starred.has(tpl.id)),
        memory,
      ),
      sort,
      search,
    )
    // An explicit sort or a search keeps its own order.
    return sort === 'relevance' && search.trim() === ''
      ? pinTemplates(sorted, pins)
      : sorted
  }, [
    templates,
    search,
    category,
    sort,
    verifiedOnly,
    facets,
    memory,
    pins,
    starred,
    starredOnly,
  ])
  const memoryCounts = useMemo(() => countMemoryBuckets(templates), [templates])
  const starterKits = useMemo(
    () => templates.filter((tpl) => tpl.category === STARTER_KITS_CATEGORY),
    [templates],
  )

  const searching = search.trim() !== ''
  const hasFilters =
    searching ||
    category !== ALL_CATEGORIES ||
    verifiedOnly ||
    starredOnly ||
    !!facets.licenseClass ||
    !!facets.arch ||
    !!facets.tag ||
    !!facets.access ||
    !!memory
  const showFeatured = !searching && !starredOnly && category === ALL_CATEGORIES
  const clearFilters = () => {
    setSearch('')
    setCategory(ALL_CATEGORIES)
    setVerifiedOnly(false)
    setStarredOnly(false)
    setFacets({})
    setMemory(undefined)
  }

  if (templatesQuery.isLoading) return <LoadingGrid />
  if (templatesQuery.isError) {
    return (
      <Alert variant="destructive">
        <TriangleAlertGlassIcon
          className="text-tone-warning"
          size="1.7em"
          aria-hidden="true"
        />
        <AlertDescription className="flex flex-wrap items-center gap-3">
          {templatesQuery.error.message}
          <Button
            type="button"
            size="sm"
            variant="outline"
            onClick={() => {
              void templatesQuery.refetch()
            }}
          >
            {t('marketplace.retry')}
          </Button>
        </AlertDescription>
      </Alert>
    )
  }

  return (
    <div className="space-y-6">
      <div className="grid grid-cols-1 gap-6 lg:grid-cols-[200px_1fr]">
        <div className="lg:sticky lg:top-4 lg:self-start">
          <TemplateCategoryRail
            categoryCounts={categoryCounts}
            total={templates.length}
            active={category}
            onChange={setCategory}
          />
        </div>
        <div className="min-w-0">
          <TemplateToolbar
            search={search}
            onSearch={setSearch}
            sort={sort}
            onSort={setSort}
            verifiedOnly={verifiedOnly}
            onVerifiedOnly={setVerifiedOnly}
            starredOnly={starredOnly}
            onStarredOnly={setStarredOnly}
            starredCount={starredCount}
            facets={facets}
            onFacets={setFacets}
            density={density}
            onDensity={setDensity}
            categoryCounts={categoryCounts}
            total={templates.length}
            category={category}
            onCategory={setCategory}
            shown={visible.length}
            tags={allTags}
            memory={memory}
            onMemory={setMemory}
            memoryCounts={memoryCounts}
            activeCount={
              activeFilterCount({
                search,
                category,
                sort,
                verifiedOnly,
                facets,
                memory,
              }) + (starredOnly ? 1 : 0)
            }
            onClear={clearFilters}
            selecting={selecting}
            onSelecting={(value) => {
              if (value) setSelecting(true)
              else stopSelecting()
            }}
          />
          {selecting || batch ? (
            <div className="mb-3 flex flex-wrap items-center gap-2">
              <p role="status" className="text-sm font-medium">
                {t('batch.selected', { count: picked.size })}
              </p>
              <Button
                type="button"
                size="sm"
                disabled={!batch && picked.size === 0}
                onClick={() => {
                  if (!batch) {
                    setBatch(templates.filter((tpl) => picked.has(tpl.id)))
                  }
                  setBatchOpen(true)
                }}
              >
                {batch ? t('batch.showProgress') : t('batch.review')}
              </Button>
              <Button
                type="button"
                size="sm"
                variant="ghost"
                disabled={picked.size === 0}
                onClick={() => {
                  setPicked(new Set())
                }}
              >
                {t('batch.clear')}
              </Button>
            </div>
          ) : null}
          {batch ? (
            <Suspense fallback={null}>
              <TemplateBatchInstallDialog
                open={batchOpen}
                templates={batch}
                projectId={projectId}
                onProjectChange={onProjectChange}
                onClose={(phase) => {
                  setBatchOpen(false)
                  if (phase === 'running') return
                  setBatch(null)
                  if (phase === 'done') stopSelecting()
                }}
              />
            </Suspense>
          ) : null}
          {toolbarExtra ? <div className="mb-3">{toolbarExtra}</div> : null}
          {showFeatured && added.length > 0 ? (
            <div className="mb-4 min-w-0">
              <TemplateFeaturedStrip
                id="template-new"
                heading={{
                  title: t('marketplace.newInVersion.title'),
                  subtitle: t('marketplace.newInVersion.subtitle'),
                  hide: t('marketplace.newInVersion.hide'),
                  show: t('marketplace.newInVersion.show'),
                }}
                templates={added}
                onSelect={onSelect}
                onDeployNow={onDeployNow}
                deployingId={deployingId}
              />
            </div>
          ) : null}
          {showFeatured && suggested.length > 0 ? (
            <div className="mb-4 min-w-0">
              <TemplateFeaturedStrip
                id="template-suggested"
                heading={{
                  title: t('marketplace.suggested.title'),
                  subtitle: t('marketplace.suggested.subtitle'),
                }}
                templates={suggested}
                onSelect={onSelect}
                onDeployNow={onDeployNow}
                deployingId={deployingId}
              />
            </div>
          ) : null}
          {showFeatured && starterKits.length > 0 ? (
            <div className="mb-4 min-w-0">
              <TemplateFeaturedStrip
                templates={starterKits}
                onSelect={onSelect}
                onDeployNow={onDeployNow}
                deployingId={deployingId}
              />
            </div>
          ) : null}
          {visible.length === 0 ? (
            <EmptyState
              icon={<PackageGlassIcon className="size-6" />}
              title={
                hasFilters
                  ? t('marketplace.empty.title')
                  : t('marketplace.empty.catalogTitle')
              }
              description={
                !hasFilters
                  ? t('marketplace.empty.catalogDescription')
                  : searching
                    ? t('marketplace.empty.filtered', {
                        category:
                          category === ALL_CATEGORIES
                            ? t('marketplace.categories.all')
                            : category,
                        query: search.trim(),
                      })
                    : t('marketplace.empty.filteredNoQuery', { category })
              }
              action={
                hasFilters ? (
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    onClick={clearFilters}
                  >
                    <XGlassIcon size="1.4em" aria-hidden="true" />
                    {t('marketplace.empty.clear')}
                  </Button>
                ) : undefined
              }
              secondaryAction={emptyAction}
            />
          ) : (
            <TemplateGrid
              templates={visible}
              density={density}
              resetKey={`${starredOnly}|${search}|${category}|${sort}|${verifiedOnly}|${facets.licenseClass ?? ''}|${facets.arch ?? ''}|${facets.access ?? ''}|${facets.tag ?? ''}|${memory ?? ''}`}
              onSelect={onSelect}
              onDeployNow={onDeployNow}
              deployingId={deployingId}
              customTemplateIds={customTemplateIds}
              picked={selecting ? picked : undefined}
              onTogglePick={togglePick}
            />
          )}
        </div>
      </div>
    </div>
  )
}
