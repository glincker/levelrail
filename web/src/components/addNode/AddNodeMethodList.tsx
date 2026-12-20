import type { ReactNode } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { ArrowRightGlassIcon, TerminalGlassIcon } from '@thesvg/ui-react'
import { BrandIcon, isBrandIconName } from '@/components/BrandIcon'
import { Badge } from '@/components/ui/badge'
import { LiftCheck } from '@/components/ui/lift-check'
import { optionCardClass } from '@/components/ui/option-card'
import { cn } from '@/lib/utils'
import { nodeProviderBrand } from '../../lib/providerBrands'
import { SectionTitle } from '@/components/ui/typography'

export type MethodChoice = 'ssh' | 'command' | CloudProviderId

export type CloudProviderId =
  'hetzner' | 'vultr' | 'digitalocean' | 'aws' | 'azure' | 'gcp' | 'oracle'

const CLOUD_PROVIDERS: readonly CloudProviderId[] = [
  'hetzner',
  'vultr',
  'digitalocean',
  'aws',
  'azure',
  'gcp',
  'oracle',
]

const NAME_KEYS = {
  hetzner: 'nodeProviders.names.hetzner',
  vultr: 'nodeProviders.names.vultr',
  digitalocean: 'nodeProviders.names.digitalocean',
  aws: 'nodeProviders.names.aws',
  azure: 'nodeProviders.names.azure',
  gcp: 'nodeProviders.names.gcp',
  oracle: 'nodes:oracle.name',
} as const

const HINT_KEYS = {
  hetzner: 'nodeProviders.hints.hetzner',
  vultr: 'nodeProviders.hints.vultr',
  digitalocean: 'nodeProviders.hints.digitalocean',
  aws: 'nodeProviders.hints.aws',
  azure: 'nodeProviders.hints.azure',
  gcp: 'nodeProviders.hints.gcp',
  oracle: 'nodes:oracle.hint',
} as const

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
        <BrandIcon
          name={name}
          className={name === 'oracle' ? 'size-8' : 'size-5'}
        />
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

function Group({
  label,
  radio,
  children,
}: {
  label: string
  radio?: boolean
  children: ReactNode
}) {
  return (
    <section className="space-y-2" aria-label={label}>
      <SectionTitle>{label}</SectionTitle>
      <div
        role={radio ? 'radiogroup' : undefined}
        aria-label={radio ? label : undefined}
        className="grid grid-cols-[minmax(0,1fr)] gap-2 @md:grid-cols-2"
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
}: {
  connected: ReadonlySet<string>
  loading: boolean
  choice: MethodChoice | null
  onChoose: (choice: MethodChoice) => void
  onBuildMachine?: () => void
  onKubernetes: () => void
}) {
  const { t } = useTranslation(['settings', 'nodes'])
  const ordered = [...CLOUD_PROVIDERS].sort(
    (a, b) => Number(connected.has(b)) - Number(connected.has(a)),
  )

  return (
    <div className="min-w-0 space-y-4 @container">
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
      <Group radio label={t('nodes:wizard.groups.cloud')}>
        {ordered.map((id) => {
          const name = t(NAME_KEYS[id])
          const brand = nodeProviderBrand(id)
          if (connected.has(id)) {
            return (
              <ChoiceTile
                key={id}
                selected={choice === id}
                onSelect={() => onChoose(id)}
                mark={<BrandDisc name={brand} />}
                title={name}
                hint={t(HINT_KEYS[id])}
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
                    ? t(HINT_KEYS[id])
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
      </Group>
      {onBuildMachine ? (
        <Group label={t('nodes:wizard.groups.build')}>
          <ActionTile
            onClick={onBuildMachine}
            mark={<BrandDisc name="docker" />}
            title={t('nodes:wizard.buildTitle')}
            hint={t('nodes:wizard.buildHint')}
          />
        </Group>
      ) : null}
      <Group label={t('nodes:wizard.groups.kubernetes')}>
        <ActionTile
          onClick={onKubernetes}
          mark={<BrandDisc name="kubernetes" />}
          title={t('nodes:wizard.k8sTitle')}
          hint={t('nodes:wizard.k8sHint')}
        />
      </Group>
    </div>
  )
}
