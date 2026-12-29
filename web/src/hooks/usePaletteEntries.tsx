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
import { setAiChatDraft } from '@/lib/aiChatSeed'
import { parseMode } from '@/lib/paletteMode'
import { usePaletteModeItems } from './usePaletteModes'
import { rankItems, relatedFor, verbOnlyInside } from '@/lib/paletteSearch'
import { arrangeResults } from '@/lib/paletteRank'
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
import {
  hitToItem,
  kindIcon,
  navigateHref,
  refName,
} from '../components/paletteHitItems'
import { loadRecentDestinations } from '../lib/recentItems'
import { useAttentionSummary } from '../components/shell/useAttentionSummary'
import { buildPaletteSuggestions } from '../components/shell/paletteSuggestions'
import { useExperimentalFeatures } from './useExperimental'
import { usePaletteAppActions } from './usePaletteAppActions'
import { useShellMode } from './useViewMode'
import { useDatabases } from '../queries/databases'
import { recentNodes } from '../lib/paletteRecents'
import { dashboardPathFor } from '../lib/viewContext'
import { useCachedResourceItems } from '../components/resourcePaletteItems'
import type { usePaletteSearch } from './usePaletteSearch'

// Verbs whose typo match may sit above pages; stop, restart and the like stay below.
const SAFE_LEAD_VERBS = new Set([
  'deploy',
  'start',
  'logs',
  'diagnose',
  'add',
  'backup',
])
const BROKEN_STATES = new Set(['failing', 'failed'])
const STATIC_SEARCH_GROUPS = new Set([
  'Problems',
  'Actions',
  'Navigate',
  'Settings',
  'Domain actions',
  'Page actions',
  'Languages',
])
const PATH_QUERY = /\?.*$/
const CREATE_INTENT = /^(?:new|create|add)\b/i
const CREATE_KEYS = [
  'action-create-app',
  'action-create-database',
  'action-create-domain',
  'action-create-project',
] as const
export const NODE_ACTION_PREFIX = 'node-action-'
const MAX_VALUE_SUGGESTIONS = 5
const STARTER_FALLBACK_COUNT = 3
// A question keeps "ask the assistant" on offer even when other rows match.
const QUESTION = /^(?:why|how|what|when|where|can|does|is)\s+\S+\s+\S/i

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
  // Same list the header chip counts, so "nothing is failing" never contradicts it.
  const attention = useAttentionSummary().visible
  const databases = useDatabases(input.open && onCanvas).data
  const deleteSavedSearch = useDeleteSavedSearch().mutate

  const mode = React.useMemo(() => parseMode(ps.text), [ps.text])
  const modeItems = usePaletteModeItems(mode, ps.setInput)
  const searching = ps.serverQuery !== ''
  const hits = React.useMemo<SearchHit[]>(
    () =>
      searching && !ps.search.isError && !ps.stale
        ? (ps.search.data?.hits ?? [])
        : [],
    [searching, ps.search.isError, ps.stale, ps.search.data],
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
      run: () => {
        setAiChatDraft(term)
        void navigate({ to: '/ai-assistant' })
      },
    })

    if (step) {
      push('step', step.header, step.items)
      return out
    }

    if (modeItems) {
      push(`mode-${mode?.kind ?? ''}`, modeItems.header, modeItems.items)
      return out
    }

    const toItem = (h: SearchHit): PaletteItem =>
      hitToItem(h, {
        t,
        navigate: looseNavigate,
        restartApp: (name) => {
          restartApp(name)
          toast.add({ title: t('restarting', { name }), type: 'success' })
        },
        applySaved: (hit) => {
          const row = savedRows?.find((s) => `saved:${s.id}` === hit.ref)
          if (row) ps.applyQuery(row.query)
        },
      })
    // The one hit the sentence asked for leads, so it is the selected row.
    const intentRef = ps.interpretation?.intent_ref
    const intentHit = intentRef
      ? hits.find((h) => h.ref === intentRef)
      : undefined
    const pushIntent = () => {
      if (!intentHit) return
      push('intent', t('groups.Intent'), [
        { ...toItem(intentHit), group: 'intent' },
      ])
    }

    // "why is my site down" is a question about failures, so only the answer is listed.
    const read = ps.interpretation
    const asksBroken =
      searching &&
      read?.verb === 'diagnose' &&
      BROKEN_STATES.has(read.state ?? '') &&
      !read.object &&
      !read.context &&
      (read.object_kind ?? 'app') !== 'database' &&
      ps.chips.length === 0
    if (asksBroken) {
      const found = hits.filter((h) => h.action?.id === 'app.diagnose')
      const names = new Set(found.map((h) => refName(h.ref)))
      const rows: PaletteItem[] = found.map((h) => ({
        ...toItem(h),
        group: 'intent',
      }))
      for (const { target } of attention) {
        const app =
          target.kind === 'app'
            ? target.name
            : target.kind === 'deploy'
              ? target.app
              : ''
        if (!app || names.has(app)) continue
        names.add(app)
        rows.push({
          key: `diagnose-${app}`,
          label: t('broken.diagnose', { name: app }),
          group: 'intent',
          icon: kindIcon('action'),
          run: () =>
            void navigate({
              to: '/apps/$name/overview',
              params: { name: app },
            }),
        })
      }
      if (rows.length === 0) {
        rows.push({
          key: 'nothing-failing',
          label: t('broken.none'),
          subtitle: t('broken.noneHint'),
          group: 'intent',
          icon: kindIcon('deployment'),
          run: () => void navigate({ to: '/deployments' }),
        })
      }
      push('intent', t('groups.Intent'), rows)
      if (isFeatureVisible('ai-chat', experimental)) {
        push('ask', t('groups.Ask'), [askAssistant(q)])
      }
      return out
    }

    const tok = ps.token
    if (!tok?.key) pushIntent()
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
      if (tok.key) pushIntent()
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
      const dests = loadRecentDestinations()
      push(
        'recent',
        groupLabel('Recent'),
        recentKeys.flatMap((k): PaletteItem[] => {
          const item = byKey.get(k)
          if (item) return [{ ...item, key: `recent-${k}`, group: 'Recent' }]
          const dest = dests[k]
          if (!dest) return []
          return [
            {
              key: `recent-${k}`,
              label: dest.label,
              subtitle: dest.subtitle,
              group: 'Recent',
              icon: kindIcon(dest.kind),
              noHistory: true,
              destination: dest,
              run: () => navigateHref(looseNavigate, dest.href),
            },
          ]
        }),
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

    // The server resolves only some create sentences (app, node, domain).
    const createItems: PaletteItem[] =
      !intentHit && CREATE_INTENT.test(q)
        ? CREATE_KEYS.flatMap((k) => {
            const item = byKey.get(k)
            return item
              ? [{ ...item, key: `create-${item.key}`, group: 'Create' }]
              : []
          })
        : []
    const createKeys = new Set<string>(CREATE_KEYS)
    push('create', t('groups.Create'), createItems)

    // Chips mean a scoped search, so built-in entries would only add noise.
    const builtIn =
      ps.chips.length > 0 || q === ''
        ? []
        : baseItems.filter(
            (i) =>
              STATIC_SEARCH_GROUPS.has(i.group) &&
              !i.key.startsWith(NODE_ACTION_PREFIX) &&
              !(createItems.length > 0 && createKeys.has(i.key)),
          )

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
    // The built-in settings entry wins over a server hit for the same page,
    // but a hit for one setting (?q=) is a different destination.
    const pagePaths = new Set(builtIn.map((i) => i.preview?.path))
    const shownHits = hits.filter(
      (h) =>
        !duplicatesNodeAction(h) &&
        !(h.kind === 'action' && verbOnlyInside(q, h.title)) &&
        !(
          h.kind === 'setting' &&
          !h.href?.includes('?q=') &&
          pagePaths.has(h.href?.replace(PATH_QUERY, ''))
        ),
    )

    const hitTitles = new Set(shownHits.map((h) => h.title.toLowerCase()))
    const jumps = jumpItems.filter((i) => !hitTitles.has(i.label.toLowerCase()))
    const grouped = shownHits.filter((h) => h.ref !== intentHit?.ref)
    const answersVerb = (h: SearchHit) => {
      const verb = read?.verb ?? ''
      return SAFE_LEAD_VERBS.has(verb) && h.action?.id.split('.')[1] === verb
    }
    const resources: { kind: string; items: PaletteItem[]; lead?: boolean }[] =
      groupHits(grouped, expanded).map((g) => {
        const items: PaletteItem[] = g.hits.map((h) => ({
          ...toItem(h),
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
        const lead = g.kind === 'action' && g.hits.some(answersVerb)
        return { kind: g.kind, items, lead }
      })
    if (jumps.length > 0) resources.unshift({ kind: 'app', items: jumps })

    const serverTemplates = new Set(
      shownHits
        .filter((h) => h.kind === 'template')
        .map((h) => h.title.toLowerCase()),
    )
    const sections = arrangeResults<PaletteItem>({
      query: q,
      items: builtIn,
      related: ps.chips.length > 0 ? [] : related.keys,
      resources,
      templates: templateItems.filter(
        (i) => !serverTemplates.has(i.label.toLowerCase()),
      ),
      expandedTemplates: expanded.has('template'),
    })
    const sectionLabel = (id: string) => {
      if (id === 'best') return t('groups.Best')
      if (id === 'Languages') return groupLabel(id)
      if (id === 'template') return groupLabel('Templates')
      return t(`kind.${id}` as 'kind.app', { defaultValue: id })
    }
    sections.forEach((s, at) =>
      push(`s${at}-${s.id}`, sectionLabel(s.id), s.items),
    )

    const alternatives =
      !ps.search.isError && !ps.stale
        ? (ps.search.data?.alternatives ?? [])
        : []
    const nothing = out.length === 0
    push(
      'alternatives',
      t('groups.Alternatives'),
      alternatives.map((a): PaletteItem => {
        const base = {
          key: `alternative-${a.type}-${a.query}`,
          group: 'ask',
        }
        if (a.type === 'logs') {
          return {
            ...base,
            label: t('fallback.logs', { term: a.query }),
            icon: kindIcon('deployment'),
            run: () =>
              looseNavigate({ to: '/log-search', search: { q: a.query } }),
          }
        }
        return {
          ...base,
          label: t(
            a.type === 'closest'
              ? 'fallback.didYouMean'
              : 'fallback.fewerWords',
            { term: a.query },
          ),
          icon: <FunnelGlassIcon size="1.4em" />,
          keepOpen: true,
          run: () => ps.applyQuery(a.query),
        }
      }),
    )
    const assistant = isFeatureVisible('ai-chat', experimental)

    if ((nothing || alternatives.length > 0) && q !== '') {
      push('ask', t('groups.Ask'), [
        {
          key: 'fallback-search-docs',
          label: t('fallback.docs', { term: q }),
          group: 'ask',
          icon: kindIcon('doc'),
          keepOpen: true,
          run: () => ps.setInput(`/${q}`),
        },
        {
          key: 'fallback-all-settings',
          label: t('fallback.settings'),
          group: 'ask',
          icon: kindIcon('setting'),
          run: () => void navigate({ to: '/settings' }),
        },
        ...(assistant ? [askAssistant(q)] : []),
      ])
    } else if (assistant && ps.chips.length === 0 && QUESTION.test(q)) {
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
    attention,
    expanded,
    expand,
    looseNavigate,
    restartApp,
    jumpItems,
  ])
}
