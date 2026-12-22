import { useId, useMemo, useState, type KeyboardEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { CloudGlassIcon, PlusGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Badge } from '@/components/ui/badge'
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from '@/components/ui/popover'
import { BrandIcon, isBrandIconName } from '@/components/BrandIcon'
import { InstallSheet } from '@/components/extensions/InstallSheet'
import { cn } from '@/lib/utils'
import { nodeProviderBrand } from '../../lib/providerBrands'
import { isProviderConnected } from '../../lib/providerConnectionState'
import { nodeProviderEntry } from '../../lib/nodeProviders/registry'
import type { ProviderCatalogEntry } from '../../lib/nodeProviders/catalog'
import {
  useProviderCatalog,
  useRefreshProviders,
} from '../../queries/providerCatalog'
import type { NodeProviderResource } from '../../types/nodeProvision'
import { providerNameKey } from './providerKeys'

type Group = 'connected' | 'available' | 'installable'
type Chip = 'connected' | 'plugin' | 'install' | 'needsNewer' | null

interface Row {
  id: string
  name: string
  logo: string
  group: Group
  chip: Chip
  disabled: boolean
  billed: boolean
  install?: ProviderCatalogEntry
}

const GROUPS: Group[] = ['connected', 'available', 'installable']

// Entry count above which the filter input appears; env so a deploy can tune it.
function searchMin(): number {
  const raw = Number(import.meta.env.VITE_PROVIDER_PICKER_SEARCH_MIN)
  return Number.isFinite(raw) && raw > 0 ? raw : 6
}

function Mark({ logo }: { logo: string }) {
  return isBrandIconName(logo) ? (
    <BrandIcon name={logo} className="size-4 shrink-0" />
  ) : (
    <CloudGlassIcon aria-hidden="true" className="size-4 shrink-0" />
  )
}

// One menu for every "Connect a cloud" action: built in, installed plugin and installable providers together.
export function ProviderPicker({
  providers,
  label,
  variant = 'default',
  onPick,
}: {
  /** Undefined while the list loads; the trigger stays in place but disabled. */
  providers: NodeProviderResource[] | undefined
  label: string
  variant?: 'default' | 'outline'
  onPick: (provider: string) => void
}) {
  const { t } = useTranslation(['settings', 'nodes', 'extensions'])
  const catalog = useProviderCatalog().data
  const refresh = useRefreshProviders()
  const listId = useId()
  const [open, setOpen] = useState(false)
  const [query, setQuery] = useState('')
  const [active, setActive] = useState(0)
  const [installing, setInstalling] = useState<ProviderCatalogEntry | null>(
    null,
  )

  const rows = useMemo<Row[]>(() => {
    const out: Row[] = []
    const known = new Set<string>()
    for (const p of providers ?? []) {
      known.add(p.provider)
      const key = providerNameKey(p.provider)
      const entry = nodeProviderEntry(p.provider)
      const connected = isProviderConnected(p)
      out.push({
        id: p.provider,
        name: key ? t(key) : (entry?.label ?? p.provider),
        logo: nodeProviderBrand(p.provider),
        group: connected ? 'connected' : 'available',
        chip: connected ? 'connected' : null,
        disabled: false,
        billed: p.provider !== 'custom',
      })
    }
    for (const c of catalog ?? []) {
      if (c.source === 'builtin' || known.has(c.id)) continue
      const installed = c.installed || c.source === 'plugin'
      out.push({
        id: c.id,
        name: c.name,
        logo: nodeProviderBrand(c.id) || c.logo,
        group: installed ? 'available' : 'installable',
        chip: installed ? 'plugin' : c.contractOk ? 'install' : 'needsNewer',
        disabled: !c.contractOk,
        billed: true,
        install: installed ? undefined : c,
      })
    }
    return out
  }, [providers, catalog, t])

  const shown = useMemo(() => {
    const q = query.trim().toLowerCase()
    const hits = q ? rows.filter((r) => r.name.toLowerCase().includes(q)) : rows
    return GROUPS.flatMap((g) => hits.filter((r) => r.group === g))
  }, [rows, query])

  const pick = (r: Row) => {
    if (r.disabled) return
    setOpen(false)
    if (r.install) setInstalling(r.install)
    else onPick(r.id)
  }

  const onKey = (e: KeyboardEvent) => {
    if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
      e.preventDefault()
      const step = e.key === 'ArrowDown' ? 1 : -1
      setActive((i) => (i + step + shown.length) % Math.max(shown.length, 1))
    } else if (e.key === 'Enter') {
      const r = shown[active]
      if (r) {
        e.preventDefault()
        pick(r)
      }
    }
  }

  const optionId = (i: number) => `${listId}-${i}`
  return (
    <>
      <Popover
        open={open}
        onOpenChange={(next) => {
          setOpen(next)
          setQuery('')
          setActive(0)
        }}
      >
        <PopoverTrigger
          render={
            <Button
              type="button"
              size="sm"
              variant={variant}
              disabled={!providers || providers.length === 0}
              aria-haspopup="listbox"
            />
          }
        >
          <PlusGlassIcon size="1.4em" aria-hidden="true" />
          {label}
        </PopoverTrigger>
        <PopoverContent
          align="end"
          className="w-72 max-w-[calc(100vw-2rem)] p-1"
        >
          {rows.length > searchMin() ? (
            <input
              autoFocus
              role="combobox"
              aria-expanded="true"
              aria-controls={listId}
              aria-activedescendant={
                shown.length ? optionId(active) : undefined
              }
              aria-label={t('extensions:picker.search')}
              placeholder={t('extensions:picker.search')}
              value={query}
              onChange={(e) => {
                setQuery(e.target.value)
                setActive(0)
              }}
              onKeyDown={onKey}
              className="mb-1 h-8 w-full rounded-md bg-muted/50 px-2 text-sm outline-none focus-visible:ring-2 focus-visible:ring-state-accent"
            />
          ) : null}
          <ul
            id={listId}
            role="listbox"
            tabIndex={rows.length > searchMin() ? -1 : 0}
            aria-label={label}
            aria-activedescendant={shown.length ? optionId(active) : undefined}
            onKeyDown={onKey}
            className="max-h-72 overflow-y-auto overflow-x-hidden"
          >
            {shown.length === 0 ? (
              <li className="px-2 py-2 text-xs text-muted-foreground">
                {t('extensions:picker.none')}
              </li>
            ) : null}
            {shown.map((r, i) => {
              const heading = i === 0 || shown[i - 1]?.group !== r.group
              return (
                <li key={r.id} role="presentation">
                  {heading ? (
                    <p
                      aria-hidden="true"
                      className="px-2 pt-2 pb-1 text-xs text-muted-foreground"
                    >
                      {t(`extensions:picker.groups.${r.group}`)}
                    </p>
                  ) : null}
                  <div
                    id={optionId(i)}
                    role="option"
                    aria-selected={i === active}
                    aria-disabled={r.disabled}
                    onMouseEnter={() => setActive(i)}
                    onClick={() => pick(r)}
                    className={cn(
                      'flex min-h-8 cursor-pointer items-center gap-2 rounded-md px-2 py-1 text-sm',
                      i === active && 'bg-muted',
                      r.disabled && 'cursor-not-allowed opacity-60',
                    )}
                  >
                    <Mark logo={r.logo} />
                    <span className="min-w-0 flex-1">
                      <span className="block truncate">{r.name}</span>
                      {r.billed ? (
                        <span className="block truncate text-xs text-muted-foreground max-sm:hidden">
                          {t('extensions:picker.billed')}
                        </span>
                      ) : null}
                    </span>
                    {r.chip ? (
                      <Badge
                        variant={r.chip === 'connected' ? 'success' : 'outline'}
                      >
                        {t(`extensions:picker.chips.${r.chip}`)}
                      </Badge>
                    ) : null}
                  </div>
                </li>
              )
            })}
          </ul>
        </PopoverContent>
      </Popover>
      {installing ? (
        <InstallSheet
          key={installing.id}
          entry={installing}
          onReady={() => void refresh()}
          onClose={() => setInstalling(null)}
        />
      ) : null}
    </>
  )
}

// ref: fc7798b87456
