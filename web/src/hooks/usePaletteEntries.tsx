import * as React from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate } from '@tanstack/react-router'
import {
  BotGlassIcon,
  FunnelGlassIcon,
  LayersGlassIcon,
  RestoreGlassIcon,
} from '@thesvg/ui-react'
import { toast } from '@/components/ui/toast'
import { parseMode } from '@/lib/paletteMode'
import { usePaletteModeItems } from './usePaletteModes'
import { rankItems, relatedFor } from '@/lib/paletteSearch'
import { STARTER_KEYS } from '@/lib/paletteSearchIndex'
import { groupHits } from '@/lib/paletteGroups'
import { KIND_VALUES, scopeKeyCompletions, type Chip } from '@/lib/paletteQuery'
import { isFeatureVisible } from '../lib/experimental'
import { useAppListOptional } from '../queries/apps'
import { useTemplatePaletteItems } from '../components/palette/useTemplatePaletteItems'
import {
  useDeleteSavedSearch,
  useSavedSearches,
  type SearchHit,
} from '../queries/search'
import {
  DEFAULT_QUICK_ACTION_KEYS,
  GROUP_ORDER,
  type PaletteItem,
} from '../components/commandPaletteData'
import type { PaletteEntry } from '../components/paletteList'
import type { ResourceRef } from '../lib/paletteResources'
import { hitToItem, kindIcon } from '../components/paletteHitItems'
import { buildPaletteSuggestions } from '../components/shell/paletteSuggestions'
import { useExperimentalFeatures } from './useExperimental'
import { usePaletteAppActions } from './usePaletteAppActions'
import { useShellMode } from './useViewMode'
import { useDatabases } from '../queries/databases'
import { recentNodes } from '../lib/paletteRecents'
import { dashboardPathFor } from '../lib/viewContext'
import { useCachedResourceItems } from '../components/resourcePaletteItems'
import type { usePaletteSearch } from './usePaletteSearch'

const STATIC_SEARCH_GROUPS = new Set([
  'Problems',
  'Actions',
  'Navigate',
  'Settings',
  'Domain actions',
  'Page actions',
  'Languages',
])
const CREATE_INTENT = /^(?:new|create|add)\b/i
const CREATE_KEYS = [
  'action-create-app',
  'action-create-database',
  'action-create-domain',
  'action-create-project',
] as const
export const NODE_ACTION_PREFIX = 'node-action-'
const MAX_STATIC_MATCHES = 5
const MAX_VALUE_SUGGESTIONS = 5
const STARTER_FALLBACK_COUNT = 3

function bucket(items: readonly PaletteItem[]): Map<string, PaletteItem[]> {
  const byGroup = new Map<string, PaletteItem[]>()
  for (const item of items) {
    byGroup.set(item.group, [...(byGroup.get(item.group) ?? []), item])
  }
  return byGroup
}

interface Input {
  open: boolean
  ps: ReturnType<typeof usePaletteSearch>
  baseItems: PaletteItem[]
  recentKeys: string[]
  expanded: ReadonlySet<string>
  expand: (kind: string) => void
  currentApp?: string
  /** Second step (for example the language list) that replaces every other entry. */
  step?: { header: string; items: PaletteItem[] } | null
  recentSearches?: readonly string[]
  applyQuery?: (q: string) => void
}

// Builds the flat header/item list the palette renders, for both the idle and the searching state.
export function usePaletteEntries(input: Input): PaletteEntry[] {
  const { ps, baseItems, recentKeys, expanded, expand } = input
  const { currentApp, step, recentSearches, applyQuery } = input
  const { t } = useTranslation('palette')
  const navigate = useNavigate()
  const experimental = useExperimentalFeatures()
  const { restartApp } = usePaletteAppActions()
  const saved = useSavedSearches()
  // The starter actions and app previews need the list, read only once the palette is open.
  const apps = useAppListOptional(input.open).data
  const onCanvas = useShellMode().mode === 'canvas'
  const databases = useDatabases(input.open && onCanvas).data
  const deleteSavedSearch = useDeleteSavedSearch().mutate

  const mode = React.useMemo(() => parseMode(ps.text), [ps.text])
  const modeItems = usePaletteModeItems(mode, ps.setInput)
  const searching = ps.serverQuery !== ''
  const failed = searching && ps.search.isError
  const hits = React.useMemo<SearchHit[]>(
    () => (searching && !ps.search.isError ? (ps.search.data?.hits ?? []) : []),
    [searching, ps.search.isError, ps.search.data],
  )
  const savedRows = saved.data
  const related = React.useMemo(() => relatedFor(ps.text), [ps.text])
  const templateItems = useTemplatePaletteItems(
    ps.text,
    ps.text.trim() !== '' && ps.chips.length === 0,
    related.templates,
  )

  const looseNavigate = React.useCallback(
    (opts: { to: string; search?: Record<string, string> }) =>
      void navigate(opts),
    [navigate],
  )

  const jumpTo = React.useCallback(
    (ref: ResourceRef) =>
      void navigate({ to: ref.to, params: ref.params, search: ref.search }),
    [navigate],
  )
  const jumpItems = useCachedResourceItems(
    ps.text.trim(),
    jumpTo,
    input.open && ps.chips.length === 0,
  )

  return React.useMemo<PaletteEntry[]>(() => {
    const out: PaletteEntry[] = []
    let index = 0
    const push = (key: string, label: string, items: PaletteItem[]) => {
      if (items.length === 0) return
      out.push({ type: 'header', key: `h-${key}`, label })
      for (const item of items) {
        out.push({ type: 'item', key: item.key, item, index: index++ })
      }
    }
    const groupLabel = (g: string) =>
      t(`groups.${g}` as 'groups.Actions', { defaultValue: g })
    const pushStatic = (items: PaletteItem[]) => {
      const byGroup = bucket(items)
      for (const g of GROUP_ORDER) {
        push(`base-${g}`, groupLabel(g), byGroup.get(g) ?? [])
      }
    }
    const q = ps.text.trim()
    const askAssistant = (term: string): PaletteItem => ({
      key: 'fallback-ask-assistant',
      label: t('modes.assistant.ask', { term }),
      group: 'assistant',
      icon: <BotGlassIcon size="1.4em" />,
      preview: {
        kind: 'assistant',
        description: t('modes.assistant.preview'),
        primaryLabel: t('modes.assistant.open'),
      },
      run: () => void navigate({ to: '/ai-assistant' }),
    })

    if (step) {
      push('step', step.header, step.items)
      return out
    }

    if (modeItems) {
      push(`mode-${mode?.kind ?? ''}`, modeItems.header, modeItems.items)
      return out
    }

    const tok = ps.token
    if (tok) {
      const head = ps.text.slice(0, tok.start)
      const filters: PaletteItem[] = scopeKeyCompletions(tok.partialKey).map(
        (key) => ({
          key: `suggest-scope-${key}`,
          label: `${key}:`,
          group: 'filters',
          icon: <FunnelGlassIcon size="1.4em" />,
          keepOpen: true,
          run: () => ps.setInput(`${head}${key}:`),
        }),
      )
      if (tok.key) {
        const key = tok.key
        const want = tok.value.toLowerCase()
        const values: string[] =
          key === 'kind'
            ? KIND_VALUES.filter((k) => k.startsWith(want))
            : ps.suggestions
                .filter((s) => s.kind === (key === 'env' ? 'environment' : key))
                .map((s) => s.text)
        for (const value of values.slice(0, MAX_VALUE_SUGGESTIONS)) {
          const chip: Chip = { key, value }
          filters.push({
            key: `suggest-value-${key}-${value}`,
            label: `${key}:${value}`,
            group: 'filters',
            icon: <FunnelGlassIcon size="1.4em" />,
            keepOpen: true,
            run: () => ps.acceptScope(chip),
          })
        }
      }
      push('filters', t('groups.filters'), filters)
    }

    if (!searching) {
      const baseItemsIdle = baseItems.filter((i) => i.group !== 'Languages')
      const byKey = new Map(baseItems.map((i) => [i.key, i]))
      const specs = buildPaletteSuggestions({
        currentApp: currentApp ? decodeURIComponent(currentApp) : undefined,
        apps: [],
        recentKeys,
        assistantEnabled: isFeatureVisible('ai-chat', experimental),
      }).filter((sp) => sp.kind !== 'app-action')
      const suggested: PaletteItem[] = specs.map((sp) => ({
        key: sp.key,
        label: sp.label,
        group: 'Suggested',
        icon:
          sp.kind === 'assistant' ? (
            <BotGlassIcon size="1.4em" />
          ) : (
            <LayersGlassIcon size="1.4em" />
          ),
        run: () =>
          void navigate(
            sp.kind === 'assistant'
              ? { to: '/ai-assistant' }
              : { to: '/apps/$name', params: { name: sp.app ?? '' } },
          ),
      }))
      if (currentApp) {
        const app = decodeURIComponent(currentApp)
        suggested.unshift({
          key: 'app-connect-source',
          label: t('connectSource', { app }),
          group: 'Suggested',
          icon: <LayersGlassIcon size="1.4em" />,
          run: () =>
            void navigate({
              to: '/apps/$name/source',
              params: { name: app },
              search: { connect: true },
            }),
        })
      }
      const starter =
        apps === undefined
          ? undefined
          : apps.length === 0
            ? STARTER_KEYS.noApps
            : STARTER_KEYS.hasApps
      const quick = (starter ?? DEFAULT_QUICK_ACTION_KEYS).flatMap((k) => {
        const item = byKey.get(k)
        if (!item) return []
        const why = starter
          ? t(`preview.starter.${k}` as 'preview.starter.nav-backups', {
              defaultValue: '',
            }) || undefined
          : undefined
        return [
          {
            ...item,
            key: `suggested-quick-${item.key}`,
            group: 'Suggested',
            subtitle: why ?? item.subtitle,
            preview: {
              kind: 'page' as const,
              ...item.preview,
              description: why ?? item.preview?.description,
            },
          },
        ]
      })
      push(
        'problems',
        groupLabel('Problems'),
        baseItemsIdle.filter((i) => i.group === 'Problems'),
      )
      // Node actions sit first so they are visible without scrolling the idle list.
      push(
        'nodeActions',
        groupLabel('Page actions'),
        baseItemsIdle.filter((i) => i.key.startsWith(NODE_ACTION_PREFIX)),
      )
      push('Suggested', groupLabel('Suggested'), [...suggested, ...quick])
      if (onCanvas) {
        const known = new Set([
          ...(apps ?? []).map((a) => `app:${a.name}`),
          ...(databases ?? []).map((d) => `database:${d.name}`),
        ])
        const recentRows = recentNodes(known).flatMap((id): PaletteItem[] => {
          const to = dashboardPathFor({ node: id })
          const name = id.slice(id.indexOf(':') + 1)
          return to
            ? [
                {
                  key: `recent-node-${id}`,
                  label: name,
                  group: 'Recent',
                  icon: <LayersGlassIcon size="1.4em" />,
                  noHistory: true,
                  run: () => void navigate({ to: to as never }),
                },
              ]
            : []
        })
        push('recentNodes', groupLabel('Recent'), recentRows)
      }
      push(
        'savedSearches',
        t('groups.savedSearches'),
        (savedRows ?? []).map((s) => ({
          key: `saved-search-${s.id}`,
          label: s.name,
          subtitle: s.query,
          group: 'savedSearches',
          icon: kindIcon('saved'),
          keepOpen: true,
          run: () => ps.applyQuery(s.query),
          removeLabel: t('saved.delete', { name: s.name }),
          onRemove: () =>
            deleteSavedSearch(s.id, {
              onSuccess: () =>
                toast.add({
                  title: t('saved.deleted', { name: s.name }),
                  type: 'success',
                }),
              onError: (e) =>
                toast.add({
                  title: t('saved.deleteFailed', { message: e.message }),
                  type: 'error',
                }),
            }),
        })),
      )
      push(
        'recentSearches',
        t('groups.recentSearches'),
        (recentSearches ?? []).slice(0, MAX_VALUE_SUGGESTIONS).map((q2) => ({
          key: `recent-search-${q2}`,
          label: q2,
          group: 'recentSearches',
          icon: <RestoreGlassIcon size="1.4em" />,
          keepOpen: true,
          run: () => applyQuery?.(q2),
        })),
      )
      pushStatic(
        baseItemsIdle.filter(
          (i) =>
            i.group !== 'Problems' && !i.key.startsWith(NODE_ACTION_PREFIX),
        ),
      )
      // Keyboard users never meet an empty palette: fall back to starter actions.
      if (out.length === 0) {
        push(
          'starters',
          groupLabel('Suggested'),
          DEFAULT_QUICK_ACTION_KEYS.slice(0, STARTER_FALLBACK_COUNT).flatMap(
            (k) => byKey.get(k) ?? [],
          ),
        )
      }
      return out
    }

    const byKey = new Map(baseItems.map((i) => [i.key, i]))
    const relatedItems: PaletteItem[] =
      ps.chips.length > 0
        ? []
        : related.keys.flatMap((k) => {
            const item = byKey.get(k)
            return item
              ? [{ ...item, key: `related-${item.key}`, group: 'Suggested' }]
              : []
          })
    const relatedKeys = new Set(related.keys)
    // Matching node actions lead, so "restart" finds the focused node before generic rows.
    const nodeMatches =
      ps.chips.length > 0 || q === ''
        ? []
        : rankItems(
            baseItems.filter((i) => i.key.startsWith(NODE_ACTION_PREFIX)),
            q,
            (i) => i.keywords,
          )
    push('nodeMatches', groupLabel('Page actions'), nodeMatches)
    push('related', groupLabel('Suggested'), relatedItems)

    // Client-only matches: the built-in fallback when search fails, and a
    // supplement to server hits otherwise. Chips mean a scoped search, so
    // static entries would only add noise.
    const createItems: PaletteItem[] = CREATE_INTENT.test(q)
      ? CREATE_KEYS.flatMap((k) => {
          const item = byKey.get(k)
          return item
            ? [{ ...item, key: `create-${item.key}`, group: 'Create' }]
            : []
        })
      : []
    const createKeys = new Set<string>(CREATE_KEYS)
    push('create', t('groups.Create'), createItems)

    const clientItems = (hideSettings: boolean): PaletteItem[] => {
      if (ps.chips.length > 0 || q === '') return []
      const counts = new Map<string, number>()
      return rankItems(baseItems, q, (i) => i.keywords).filter((i) => {
        if (!STATIC_SEARCH_GROUPS.has(i.group)) return false
        if (relatedKeys.has(i.key)) return false
        if (i.key.startsWith(NODE_ACTION_PREFIX)) return false
        if (createItems.length > 0 && createKeys.has(i.key)) return false
        if (hideSettings && i.group === 'Settings') return false
        const n = (counts.get(i.group) ?? 0) + 1
        counts.set(i.group, n)
        return n <= MAX_STATIC_MATCHES
      })
    }

    // A matched node action replaces the generic server row for the same app.
    const nodeHitKeys = new Map(
      nodeMatches.map((i) => [i.key, i.subtitle ?? ''] as const),
    )
    const duplicatesNodeAction = (h: SearchHit) => {
      const key =
        h.action?.id === 'app.restart'
          ? 'node-action-restart'
          : h.action?.id === 'app.redeploy'
            ? 'node-action-redeploy'
            : ''
      const sub = nodeHitKeys.get(key)
      return sub !== undefined && sub.endsWith(` ${h.app_name ?? ''}`)
    }
    const shownHits = hits.filter((h) => !duplicatesNodeAction(h))

    const hitTitles = new Set(shownHits.map((h) => h.title.toLowerCase()))
    push(
      'jump',
      t('groups.Jump'),
      jumpItems.filter((i) => !hitTitles.has(i.label.toLowerCase())),
    )

    if (failed) {
      pushStatic(clientItems(false))
      push('Templates', groupLabel('Templates'), templateItems)
      return out
    }

    const applySaved = (hit: SearchHit) => {
      const row = savedRows?.find((s) => `saved:${s.id}` === hit.ref)
      if (row) ps.applyQuery(row.query)
    }
    // A language query is a command, not a search: list it above any server hits.
    const staticEarly = clientItems(false).some(
      (i) => i.group === 'Languages' || i.key === 'action-change-language',
    )
    if (staticEarly)
      pushStatic(clientItems(hits.some((h) => h.kind === 'setting')))
    for (const g of groupHits(shownHits, expanded)) {
      const items = g.hits.map((h) => ({
        ...hitToItem(h, {
          t,
          navigate: looseNavigate,
          restartApp: (name) => {
            restartApp(name)
            toast.add({ title: t('restarting', { name }), type: 'success' })
          },
          applySaved,
        }),
        group: g.kind,
      }))
      if (g.total > g.hits.length) {
        items.push({
          key: `more-${g.kind}`,
          label: t('showAll', { count: g.total }),
          group: g.kind,
          icon: kindIcon(g.kind),
          keepOpen: true,
          run: () => expand(g.kind),
        })
      }
      push(
        `kind-${g.kind}`,
        t(`kind.${g.kind}` as 'kind.app', { defaultValue: g.kind }),
        items,
      )
    }
    const staticItems = clientItems(hits.some((h) => h.kind === 'setting'))
    if (!staticEarly) pushStatic(staticItems)
    const serverTemplates = new Set(
      hits
        .filter((h) => h.kind === 'template')
        .map((h) => h.title.toLowerCase()),
    )
    push(
      'Templates',
      groupLabel('Templates'),
      templateItems.filter((i) => !serverTemplates.has(i.label.toLowerCase())),
    )
    if (out.length === 0 && ps.chips.length === 0 && q !== '') {
      push('ask', t('groups.Ask'), [askAssistant(q)])
    }
    return out
  }, [
    apps,
    databases,
    onCanvas,
    mode,
    modeItems,
    related,
    templateItems,
    t,
    ps,
    searching,
    failed,
    baseItems,
    currentApp,
    recentKeys,
    savedRows,
    step,
    recentSearches,
    applyQuery,
    deleteSavedSearch,
    experimental,
    navigate,
    hits,
    expanded,
    expand,
    looseNavigate,
    restartApp,
    jumpItems,
  ])
}
