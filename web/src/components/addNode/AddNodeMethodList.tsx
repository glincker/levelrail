import { useEffect, useRef, useState, type ReactNode } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  ArrowRightGlassIcon,
  ChevronDownGlassIcon,
  CloudGlassIcon,
  TerminalGlassIcon,
} from '@thesvg/ui-react'
import { BrandIcon, isBrandIconName } from '@/components/BrandIcon'
import { Badge } from '@/components/ui/badge'
import { LiftCheck } from '@/components/ui/lift-check'
import { optionCardClass } from '@/components/ui/option-card'
import { cn } from '@/lib/utils'
import { brandMarkSize, nodeProviderBrand } from '../../lib/providerBrands'
import { SectionTitle } from '@/components/ui/typography'
import {
  NODE_PROVIDER_IDS,
  nodeProviderEntry,
  type NodeProviderId,
  type PluginProviderEntry,
} from '@/lib/nodeProviders/registry'

export type MethodChoice = 'ssh' | 'command' | CloudProviderId

export type CloudProviderId = NodeProviderId

const CLOUD_PROVIDERS = NODE_PROVIDER_IDS

// Providers shown before the rest fold behind one row, so step 1 fits without scrolling.
const VISIBLE_PROVIDERS = 4

function nameKeyOf(id: CloudProviderId): string {
  return nodeProviderEntry(id)?.nameKey ?? id
}

function hintKeyOf(id: CloudProviderId): string {
  return nodeProviderEntry(id)?.hintKey ?? id
}

// Lifted matte disc that carries a brand mark; muted when the tile is not actionable.
function Disc({ children, muted }: { children: ReactNode; muted?: boolean }) {
  return (
    <span
      aria-hidden="true"
      className={cn(
        'grid size-10 shrink-0 place-items-center rounded-full bg-card shadow-(--glinr-elev-2) ring-1 ring-foreground/10',
        muted && 'opacity-60 grayscale',
      )}
    >
      {children}
    </span>
  )
}

function BrandDisc({ name, muted }: { name: string; muted?: boolean }) {
  return (
    <Disc muted={muted}>
      {isBrandIconName(name) ? (
        <BrandIcon name={name} className={brandMarkSize(name)} />
      ) : (
        <span className="text-sm font-medium text-foreground">
          {name.slice(0, 1)}
        </span>
      )}
    </Disc>
  )
}

// Title and badge share a wrapping row so a long locale drops the badge under the title instead of clipping.
function TileText({
  title,
  hint,
  badge,
}: {
  title: string
  hint: string
  badge?: ReactNode
}) {
  return (
    <span className="min-w-0 flex-1">
      <span className="flex flex-wrap items-center gap-x-2 gap-y-1">
        <span className="min-w-0 text-sm font-medium break-words text-foreground">
          {title}
        </span>
        {badge ? <span className="shrink-0">{badge}</span> : null}
      </span>
      <span className="mt-0.5 line-clamp-2 block text-xs break-words text-muted-foreground">
        {hint}
      </span>
    </span>
  )
}

const TILE_BASE = 'flex w-full min-w-0 items-center gap-3 p-3 pr-10'

// Pick-one tile: the marker is always rendered and only toggled invisible, so selecting never shifts layout.
function ChoiceTile({
  selected,
  onSelect,
  mark,
  title,
  hint,
  badge,
}: {
  selected: boolean
  onSelect: () => void
  mark: ReactNode
  title: string
  hint: string
  badge?: ReactNode
}) {
  return (
    <button
      type="button"
      role="radio"
      aria-checked={selected}
      data-selected={selected}
      onClick={onSelect}
      className={optionCardClass(selected, TILE_BASE)}
    >
      {mark}
      <TileText title={title} hint={hint} badge={badge} />
      <LiftCheck className={cn(!selected && 'invisible')} />
    </button>
  )
}

function ActionTile({
  onClick,
  mark,
  title,
  hint,
}: {
  onClick: () => void
  mark: ReactNode
  title: string
  hint: string
}) {
  return (
    <button
      type="button"
      onClick={onClick}
      className={optionCardClass(false, TILE_BASE)}
    >
      {mark}
      <TileText title={title} hint={hint} />
      <ArrowRightGlassIcon
        aria-hidden="true"
        className="absolute top-1/2 right-3 size-4 -translate-y-1/2 text-muted-foreground"
      />
    </button>
  )
}

// A provider plugin tile: one primary action per install state, same footprint as built in tiles.
function PluginTile({
  plugin,
  selected,
  onChoose,
  onEnable,
}: {
  plugin: PluginProviderEntry
  selected: boolean
  onChoose?: (id: string) => void
  onEnable?: (id: string) => void
}) {
  const { t } = useTranslation('nodePlugins')
  const mark = plugin.brand ? (
    <BrandDisc name={plugin.brand} muted={plugin.state !== 'enabled'} />
  ) : (
    <Disc muted={plugin.state !== 'enabled'}>
      <CloudGlassIcon aria-hidden="true" className="size-5" />
    </Disc>
  )
  const badge = <Badge variant="outline">{t('badge')}</Badge>
  if (plugin.state === 'enabled') {
    return (
      <ChoiceTile
        selected={selected}
        onSelect={() => onChoose?.(plugin.id)}
        mark={mark}
        title={plugin.label}
        hint={t('hint.enabled')}
        badge={badge}
      />
    )
  }
  const actionClass =
    'inline-flex shrink-0 items-center rounded-full bg-card px-2.5 py-1 text-xs font-medium text-foreground shadow-(--glinr-elev-1) hover:shadow-(--glinr-elev-2) focus-visible:ring-2 focus-visible:ring-state-accent focus-visible:outline-none max-sm:min-h-8'
  return (
    <div className="relative flex w-full min-w-0 items-center gap-3 rounded-(--glinr-radius-card) bg-muted/30 p-3">
      {mark}
      <TileText
        title={plugin.label}
        hint={t(`hint.${plugin.state}`)}
        badge={badge}
      />
      {plugin.state === 'available' ? (
        <Link to="/settings/plugins" className={actionClass}>
          {t('install')}
        </Link>
      ) : (
        <button
          type="button"
          onClick={() => onEnable?.(plugin.id)}
          className={actionClass}
        >
          {t('enable')}
        </button>
      )}
    </div>
  )
}

function Group({
  label,
  radio,
  single,
  children,
}: {
  label: string
  radio?: boolean
  /** One tile in a half width slot: no inner second column. */
  single?: boolean
  children: ReactNode
}) {
  return (
    <section className="space-y-2" aria-label={label}>
      <SectionTitle>{label}</SectionTitle>
      <div
        role={radio ? 'radiogroup' : undefined}
        aria-label={radio ? label : undefined}
        className={cn(
          'grid grid-cols-[minmax(0,1fr)] gap-2',
          !single && '@md:grid-cols-2',
        )}
      >
        {children}
      </div>
    </section>
  )
}

// Step 1 of Add server: what is being connected. Own machines lead, connected clouds
// come first and are selectable, build machine and cluster are one-click hand-offs.
export function AddNodeMethodList({
  connected,
  loading,
  choice,
  onChoose,
  onBuildMachine,
  onKubernetes,
  pluginProviders = [],
  onChoosePlugin,
  onEnablePlugin,
}: {
  connected: ReadonlySet<string>
  loading: boolean
  choice: MethodChoice | null
  onChoose: (choice: MethodChoice) => void
  onBuildMachine?: () => void
  onKubernetes: () => void
  /** Provider plugins the server knows, listed after the built in ones inside More. */
  pluginProviders?: readonly PluginProviderEntry[]
  onChoosePlugin?: (id: string) => void
  onEnablePlugin?: (id: string) => void
}) {
  const { t } = useTranslation(['settings', 'nodes', 'common', 'nodePlugins'])
  const ordered = [...CLOUD_PROVIDERS].sort(
    (a, b) => Number(connected.has(b)) - Number(connected.has(a)),
  )
  const [expanded, setExpanded] = useState(false)
  const listRef = useRef<HTMLDivElement>(null)
  const focusFirstRevealed = useRef(false)
  // A chosen provider past the fold opens the list once and it then stays open.
  const chosenHidden =
    choice !== null &&
    choice !== 'ssh' &&
    choice !== 'command' &&
    ordered.indexOf(choice) >= VISIBLE_PROVIDERS
  if (chosenHidden && !expanded) setExpanded(true)
  useEffect(() => {
    if (!expanded || !focusFirstRevealed.current) return
    focusFirstRevealed.current = false
    const items = listRef.current?.querySelectorAll<HTMLElement>(
      'a[href], button, [role="radio"]',
    )
    items?.[VISIBLE_PROVIDERS]?.focus()
  }, [expanded])
  const shown = expanded ? ordered : ordered.slice(0, VISIBLE_PROVIDERS)
  const folded = !expanded && ordered.length > VISIBLE_PROVIDERS

  return (
    <div className="min-w-0 space-y-3 @container">
      <Group radio label={t('nodes:wizard.groups.linux')}>
        <ChoiceTile
          selected={choice === 'ssh'}
          onSelect={() => onChoose('ssh')}
          mark={<BrandDisc name="linux" />}
          title={t('nodeProviders.addNodeDialog.sshTitle')}
          hint={t('nodeProviders.addNodeDialog.sshHint')}
          badge={<Badge variant="success">{t('nodes:join.recommended')}</Badge>}
        />
        <ChoiceTile
          selected={choice === 'command'}
          onSelect={() => onChoose('command')}
          mark={
            <Disc>
              <TerminalGlassIcon aria-hidden="true" className="size-5" />
            </Disc>
          }
          title={t('nodeProviders.addNodeDialog.manualTitle')}
          hint={t('nodeProviders.addNodeDialog.manualHint')}
        />
      </Group>
      <div className="grid grid-cols-[minmax(0,1fr)] gap-3 @md:grid-cols-2">
        {onBuildMachine ? (
          <Group single label={t('nodes:wizard.groups.build')}>
            <ActionTile
              onClick={onBuildMachine}
              mark={<BrandDisc name="docker" />}
              title={t('nodes:wizard.buildTitle')}
              hint={t('nodes:wizard.buildHint')}
            />
          </Group>
        ) : null}
        <Group single label={t('nodes:wizard.groups.kubernetes')}>
          <ActionTile
            onClick={onKubernetes}
            mark={<BrandDisc name="kubernetes" />}
            title={t('nodes:wizard.k8sTitle')}
            hint={t('nodes:wizard.k8sHint')}
          />
        </Group>
      </div>
      <div ref={listRef}>
        <Group radio label={t('nodes:wizard.groups.cloud')}>
          {shown.map((id) => {
            const name = t(nameKeyOf(id))
            const brand = nodeProviderBrand(id)
            if (connected.has(id)) {
              return (
                <ChoiceTile
                  key={id}
                  selected={choice === id}
                  onSelect={() => onChoose(id)}
                  mark={<BrandDisc name={brand} />}
                  title={name}
                  hint={t(hintKeyOf(id))}
                  badge={
                    <Badge variant="success">
                      {t('nodeProviders.connected')}
                    </Badge>
                  }
                />
              )
            }
            return (
              <div
                key={id}
                className="relative flex w-full min-w-0 items-center gap-3 rounded-(--glinr-radius-card) bg-muted/30 p-3"
              >
                <BrandDisc name={brand} muted />
                <TileText
                  title={name}
                  hint={
                    loading
                      ? t(hintKeyOf(id))
                      : t('nodeProviders.addNodeDialog.connectFirst', {
                          provider: name,
                        })
                  }
                />
                {loading ? null : (
                  <Link
                    to="/settings/node-providers"
                    search={{ connect: id }}
                    className="shrink-0 rounded-full bg-card px-2.5 py-1 text-xs font-medium text-foreground shadow-(--glinr-elev-1) hover:shadow-(--glinr-elev-2) focus-visible:ring-2 focus-visible:ring-state-accent focus-visible:outline-none"
                  >
                    {t('nodeProviders.connect')}
                  </Link>
                )}
              </div>
            )
          })}
          {expanded
            ? pluginProviders.map((p) => (
                <PluginTile
                  key={p.id}
                  plugin={p}
                  selected={choice === p.id}
                  onChoose={onChoosePlugin}
                  onEnable={onEnablePlugin}
                />
              ))
            : null}
        </Group>
      </div>
      {folded ? (
        <button
          type="button"
          aria-expanded={false}
          onClick={() => {
            focusFirstRevealed.current = true
            setExpanded(true)
          }}
          className="inline-flex min-h-8 items-center gap-1.5 text-sm font-medium text-muted-foreground hover:text-foreground focus-visible:ring-2 focus-visible:ring-state-accent focus-visible:outline-none"
        >
          {t('common:appTabs.more')}
          <ChevronDownGlassIcon aria-hidden="true" className="size-5" />
        </button>
      ) : null}
    </div>
  )
}
