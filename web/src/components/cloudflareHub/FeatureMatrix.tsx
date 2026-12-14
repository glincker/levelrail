import {
  useId,
  useRef,
  useState,
  type KeyboardEvent,
  type ComponentType,
  type SVGProps,
} from 'react'
import { useTranslation } from 'react-i18next'
import {
  CertificateGlassIcon,
  CheckGlassIcon,
  ChevronDownGlassIcon,
  CopyGlassIcon,
  DatabaseGlassIcon,
  FileTextGlassIcon,
  GlobeGlassIcon,
  KeyGlassIcon,
  LockGlassIcon,
  NetworkGlassIcon,
  RouteGlassIcon,
  ZapGlassIcon,
} from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button, buttonVariants } from '@/components/ui/button'
import { featureState } from '@/lib/cloudflareHub'
import type { CloudflareFeature } from '../../queries/cloudflareHub'

const NAME_KEYS = {
  account: 'features.account',
  zones: 'features.zones',
  dns: 'features.dns',
  ssl: 'features.ssl',
  tunnels: 'features.tunnels',
  r2: 'features.r2',
  pages: 'features.pages',
  workers: 'features.workers',
  access: 'features.access',
} as const

const UNLOCK_KEYS = {
  account: 'unlocks.account',
  zones: 'unlocks.zones',
  dns: 'unlocks.dns',
  ssl: 'unlocks.ssl',
  tunnels: 'unlocks.tunnels',
  r2: 'unlocks.r2',
  pages: 'unlocks.pages',
  workers: 'unlocks.workers',
  access: 'unlocks.access',
} as const

type Glyph = ComponentType<SVGProps<SVGSVGElement>>
const ICONS: Record<keyof typeof NAME_KEYS, Glyph> = {
  account: KeyGlassIcon,
  zones: NetworkGlassIcon,
  dns: GlobeGlassIcon,
  ssl: CertificateGlassIcon,
  tunnels: RouteGlassIcon,
  r2: DatabaseGlassIcon,
  pages: FileTextGlassIcon,
  workers: ZapGlassIcon,
  access: LockGlassIcon,
}

function isKnown(name: string): name is keyof typeof NAME_KEYS {
  return name in NAME_KEYS
}

function CopyChip({ scope }: Readonly<{ scope: string }>) {
  const { t } = useTranslation('cloudflareHub')
  const [copied, setCopied] = useState(false)
  const copy = () => {
    void navigator.clipboard.writeText(scope).then(() => {
      setCopied(true)
      window.setTimeout(() => setCopied(false), 1500)
    })
  }
  return (
    <button
      type="button"
      onClick={copy}
      aria-label={`${t('copyScope')}: ${scope}`}
      className="flex w-full items-center gap-1.5 rounded-md bg-muted px-2 py-1 text-left font-mono text-xs transition-colors duration-150 hover:bg-muted/70 focus-visible:outline-2 focus-visible:outline-ring motion-reduce:transition-none"
    >
      <span className="min-w-0 flex-1 break-words">{scope}</span>
      {copied ? (
        <CheckGlassIcon className="size-3.5 shrink-0" />
      ) : (
        <CopyGlassIcon className="size-3.5 shrink-0 text-muted-foreground" />
      )}
      <span role="status" className="sr-only">
        {copied ? t('copied') : ''}
      </span>
    </button>
  )
}

function Tile({
  f,
  open,
  onToggle,
}: Readonly<{ f: CloudflareFeature; open: boolean; onToggle: () => void }>) {
  const { t } = useTranslation('cloudflareHub')
  const id = useId()
  const state = featureState(f)
  const key = isKnown(f.feature) ? f.feature : null
  const Icon = key ? ICONS[key] : KeyGlassIcon
  const dataState = open ? 'open' : 'closed'
  return (
    <li
      data-state={dataState}
      className="group rounded-lg bg-muted/40 transition-colors duration-150 hover:bg-muted/60 motion-reduce:transition-none"
    >
      <button
        type="button"
        data-tile-toggle=""
        aria-expanded={open}
        aria-controls={id}
        onClick={onToggle}
        className="flex w-full items-center gap-2 rounded-lg p-3 text-left focus-visible:outline-2 focus-visible:outline-ring"
      >
        <Icon className="size-4 shrink-0 text-muted-foreground motion-safe:transition-transform motion-safe:duration-150 group-hover:translate-x-0.5 group-focus-within:translate-x-0.5" />
        <span className="min-w-0 flex-1 truncate text-sm font-medium">
          {key ? t(NAME_KEYS[key]) : f.feature}
        </span>
        <Badge
          variant={
            state === 'ready'
              ? 'success'
              : state === 'missing'
                ? 'warning'
                : 'muted'
          }
        >
          {state === 'ready' ? (
            <span
              aria-hidden="true"
              className="mr-1 inline-block size-1.5 rounded-full bg-success motion-safe:animate-pulse"
            />
          ) : null}
          {t(`state.${state}`)}
        </Badge>
        <ChevronDownGlassIcon className="size-4 shrink-0 text-muted-foreground motion-safe:transition-transform motion-safe:duration-150 group-data-[state=open]:rotate-180" />
      </button>
      <div
        id={id}
        data-state={dataState}
        className="grid grid-rows-[0fr] data-[state=open]:grid-rows-[1fr] motion-safe:transition-[grid-template-rows] motion-safe:duration-200 motion-safe:ease-out"
      >
        <div className="overflow-hidden" inert={!open}>
          <div className="grid gap-2 px-3 pb-3 opacity-0 group-data-[state=open]:opacity-100 motion-safe:transition-opacity motion-safe:delay-100 motion-safe:duration-150">
            {key ? (
              <p className="text-xs text-muted-foreground">
                {t(UNLOCK_KEYS[key])}
              </p>
            ) : null}
            {state !== 'ready' && f.missing_scope ? (
              <CopyChip scope={f.missing_scope} />
            ) : null}
            {state === 'missing' && f.edit_url ? (
              <a
                href={f.edit_url}
                target="_blank"
                rel="noreferrer noopener"
                className={buttonVariants({ size: 'sm', variant: 'outline' })}
              >
                {t('editToken')}
              </a>
            ) : (
              <div className="grid gap-1">
                <Button type="button" size="sm" variant="outline" disabled>
                  {t('editToken')}
                </Button>
                <p className="text-xs text-muted-foreground">
                  {state === 'ready'
                    ? t('noActionReady')
                    : t('noActionUnknown')}
                </p>
              </div>
            )}
          </div>
        </div>
      </div>
    </li>
  )
}

export function FeatureMatrix({
  features,
}: Readonly<{ features: CloudflareFeature[] }>) {
  const { t } = useTranslation('cloudflareHub')
  const [openKey, setOpenKey] = useState<string | null>(null)
  const listRef = useRef<HTMLUListElement>(null)

  // Arrow keys move focus between tile toggles; one fold is open at a time.
  const onKeyDown = (e: KeyboardEvent<HTMLUListElement>) => {
    const keys = [
      'ArrowRight',
      'ArrowDown',
      'ArrowLeft',
      'ArrowUp',
      'Home',
      'End',
    ]
    if (!keys.includes(e.key)) return
    const items = Array.from(
      listRef.current?.querySelectorAll<HTMLButtonElement>(
        '[data-tile-toggle]',
      ) ?? [],
    )
    const at = items.indexOf(document.activeElement as HTMLButtonElement)
    if (at < 0) return
    e.preventDefault()
    const last = items.length - 1
    const next =
      e.key === 'Home'
        ? 0
        : e.key === 'End'
          ? last
          : e.key === 'ArrowRight' || e.key === 'ArrowDown'
            ? Math.min(last, at + 1)
            : Math.max(0, at - 1)
    items[next]?.focus()
  }

  return (
    <ul
      ref={listRef}
      aria-label={t('matrixTitle')}
      onKeyDown={onKeyDown}
      className="grid grid-cols-[repeat(auto-fill,minmax(15rem,1fr))] items-start gap-2"
    >
      {features.map((f) => (
        <Tile
          key={f.feature}
          f={f}
          open={openKey === f.feature}
          onToggle={() => setOpenKey(openKey === f.feature ? null : f.feature)}
        />
      ))}
    </ul>
  )
}

// ref: 83982dc08d7e
