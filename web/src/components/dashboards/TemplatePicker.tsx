import { useId, useState, type ReactNode } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Skeleton } from '@/components/ui/skeleton'
import { LoadError } from '@/components/LoadError'
import { cn } from '@/lib/utils'
import {
  fillTemplateTarget,
  isTemplateKey,
  widgetTitle,
} from '@/lib/dashboardGrid'
import { useAppListOptional } from '@/queries/apps'
import {
  missingAnySources,
  missingSources,
  useConnectedSources,
} from '@/queries/connectedSources'
import { useDashboardTemplates } from '@/queries/customDashboards'
import type { DashboardDoc, DashboardTemplate } from '@/types/dashboards'

// Shown first: the role based views; the rest keep the server order.
const FEATURED = ['operations', 'leadership', 'capacity']
const rank = (key: string) => {
  const i = FEATURED.indexOf(key)
  return i < 0 ? FEATURED.length : i
}

const WIRE_SPAN = {
  S: 'col-span-1',
  M: 'col-span-2',
  L: 'col-span-4',
} as const

const WIRE =
  'grid h-16 auto-rows-[0.625rem] grid-cols-4 content-start gap-1 overflow-hidden rounded-md bg-muted/40 p-1.5'

/** Empty tiles in the grid's own proportions, so layouts compare at a glance. */
export function Wireframe({ doc, name }: { doc: DashboardDoc; name: string }) {
  const { t } = useTranslation('dashboards')
  const widgets = doc.widgets
    .map((w) =>
      widgetTitle({ ...w, target: undefined }, t(`widget.type.${w.type}`)),
    )
    .join(', ')
  return (
    <span
      role="img"
      aria-label={`${t('template.contents', { name })}: ${widgets}`}
      className={WIRE}
    >
      {doc.widgets.map((w) => (
        <span
          key={w.id}
          className={cn(
            'rounded-xs border border-muted-foreground/30 bg-card',
            WIRE_SPAN[w.size],
          )}
        />
      ))}
    </span>
  )
}

/** One pickable layout: a wireframe over its name and one line about it. */
export function LayoutTile({
  name,
  description,
  preview,
  disabled,
  onClick,
  children,
}: {
  name: string
  description: string
  preview: ReactNode
  disabled?: boolean
  onClick: () => void
  /** Extra control under the tile, such as the app to read from. */
  children?: ReactNode
}) {
  const id = useId()
  return (
    <li className="flex flex-col gap-2">
      <button
        type="button"
        disabled={disabled}
        aria-labelledby={`${id}-name`}
        aria-describedby={`${id}-about`}
        onClick={onClick}
        className="flex flex-1 cursor-pointer flex-col gap-2 rounded-lg border border-border bg-card p-2.5 text-left outline-none hover:border-state-accent focus-visible:ring-2 focus-visible:ring-ring disabled:cursor-not-allowed disabled:opacity-60 disabled:hover:border-border"
      >
        {preview}
        <span id={`${id}-name`} className="text-sm font-medium">
          {name}
        </span>
        <span id={`${id}-about`} className="text-xs text-muted-foreground">
          {description}
        </span>
      </button>
      {children}
    </li>
  )
}

/** A dashed tile for choices that are not a ready-made layout. */
export function EmptyWireframe({ children }: { children?: ReactNode }) {
  return (
    <span className="flex h-16 items-center justify-center rounded-md border border-dashed border-muted-foreground/40 text-muted-foreground">
      {children}
    </span>
  )
}

function TemplateCard({
  tpl,
  apps,
  noApps,
  connected,
  busy,
  onPick,
}: {
  tpl: DashboardTemplate
  apps: string[]
  /** The app list loaded and is empty. */
  noApps: boolean
  connected: ReadonlySet<string>
  busy: boolean
  onPick: (doc: DashboardDoc) => void
}) {
  const { t } = useTranslation('dashboards')
  const [picked, setApp] = useState('')
  const app = picked || (apps[0] ?? '')
  const needsApp = tpl.needs_target === 'app'
  const key = tpl.key
  const missing = [
    ...missingSources(tpl.requires, connected),
    ...missingAnySources(tpl.requires_any, connected),
  ]
  const name = isTemplateKey(key) ? t(`template.${key}.name`) : tpl.doc.name
  const description = isTemplateKey(key)
    ? t(`template.${key}.description`)
    : (tpl.doc.description ?? '')
  return (
    <LayoutTile
      name={name}
      description={
        missing.length > 0
          ? t('template.needs', { source: missing.join(' / ') })
          : description
      }
      preview={<Wireframe doc={tpl.doc} name={name} />}
      disabled={busy || missing.length > 0 || (needsApp && app === '')}
      onClick={() =>
        onPick({
          ...tpl.doc,
          widgets: needsApp
            ? fillTemplateTarget(tpl.doc.widgets, app)
            : tpl.doc.widgets,
        })
      }
    >
      {needsApp && missing.length === 0 && !noApps ? (
        <Select
          value={app}
          onValueChange={(v) => {
            if (v) setApp(v)
          }}
        >
          <SelectTrigger
            className="w-full"
            aria-label={t('template.pickApp', { name })}
          >
            <SelectValue placeholder={t('add.targetPlaceholder')} />
          </SelectTrigger>
          <SelectContent>
            {apps.map((a) => (
              <SelectItem key={a} value={a}>
                {a}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      ) : null}
      {needsApp && missing.length === 0 && noApps ? (
        <p className="text-xs text-muted-foreground">
          {t('template.noApps')}{' '}
          <Link to="/apps" className="underline underline-offset-2">
            {t('template.goToApps')}
          </Link>
        </p>
      ) : null}
    </LayoutTile>
  )
}

/** One click starter dashboards; app based ones are prefilled with the first app. */
export function TemplatePicker({
  busy,
  before,
  after,
  onPick,
}: {
  busy: boolean
  /** Extra tiles around the starters. */
  before?: ReactNode
  after?: ReactNode
  onPick: (doc: DashboardDoc) => void
}) {
  const { t } = useTranslation('dashboards')
  const templates = useDashboardTemplates()
  const apps = useAppListOptional()
  const names = (apps.data ?? []).map((a) => a.name)
  const connected = useConnectedSources()
  return (
    <section aria-label={t('template.label')}>
      <ul className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
        {before}
        {templates.isPending ? (
          <li>
            <Skeleton className="h-36 w-full" />
          </li>
        ) : null}
        {templates.isError && templates.data === undefined ? (
          <li className="sm:col-span-2">
            <LoadError
              error={templates.error}
              onRetry={() => void templates.refetch()}
            />
          </li>
        ) : null}
        {[...(templates.data ?? [])]
          .sort((a, b) => rank(a.key) - rank(b.key))
          .map((tpl) => (
            <TemplateCard
              key={tpl.key}
              tpl={tpl}
              apps={names}
              noApps={apps.data?.length === 0}
              connected={connected}
              busy={busy}
              onPick={onPick}
            />
          ))}
        {after}
      </ul>
    </section>
  )
}
