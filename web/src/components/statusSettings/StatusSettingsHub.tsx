import { lazy, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { LoadError } from '@/components/LoadError'
import { ListSkeleton } from '@/components/ui/list-skeleton'
import {
  Sheet,
  SheetContent,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import { useBrand } from '../../hooks/useBrand'
import { useMediaQuery } from '../../hooks/useMediaQuery'
import { useSettingPanel } from '../../hooks/useSettingPanel'
import { ApiError } from '../../lib/apiError'
import { clientName } from '../../lib/cliCommand'
import { statusPageCommands } from '../../lib/statusPageCommands'
import {
  isStatusSettingId,
  STATUS_SETTING_GROUPS,
  STATUS_SETTINGS,
  type StatusSettingId,
} from '../../lib/statusPageSettingsIndex'
import {
  useStatusPageSettings,
  type StatusPageSettings,
} from '../../queries/statusPage'
import { InPageSearch } from '../settingsKit/InPageSearch'
import { SettingIndexRow } from '../settingsKit/SettingIndexRow'
import { SettingSheet } from '../settingsKit/SettingSheet'
import { BrandingForm, PageBasicsForm } from './PageBasicsForm'
import { StatusHero } from './StatusHero'
import { StatusLivePreview } from './StatusLivePreview'
import { StatusPasswordForm } from './StatusPasswordForm'
import { useStatusRowValues } from './useStatusRowValues'

const Domain = lazy(() =>
  import('./StatusDomainPanel').then((m) => ({ default: m.StatusDomainPanel })),
)
const Components = lazy(() =>
  import('../StatusComponentsPanel').then((m) => ({
    default: m.StatusComponentsPanel,
  })),
)
const ExtraPages = lazy(() =>
  import('./StatusSubPagesSection').then((m) => ({
    default: m.StatusSubPagesSection,
  })),
)
const Incidents = lazy(() =>
  import('../StatusIncidentsPanel').then((m) => ({
    default: m.StatusIncidentsPanel,
  })),
)
const Subscribers = lazy(() =>
  import('../StatusSubscribersCard').then((m) => ({
    default: m.StatusSubscribersCard,
  })),
)
const Webhooks = lazy(() =>
  import('../StatusWebhooksPanel').then((m) => ({
    default: m.StatusWebhooksPanel,
  })),
)
const Links = lazy(() =>
  import('../StatusPublicLinks').then((m) => ({
    default: m.StatusPublicLinks,
  })),
)
const Uptime = lazy(() =>
  import('./UptimeMonth').then((m) => ({ default: m.UptimeMonth })),
)

export function StatusSettingsHub() {
  const { data, isLoading, error, refetch } = useStatusPageSettings()
  if (isLoading) return <ListSkeleton rows={4} />
  if (error || !data) {
    return <Unavailable error={error} onRetry={() => void refetch()} />
  }
  return <Loaded saved={data} />
}

function Unavailable({
  error,
  onRetry,
}: {
  error: Error | null
  onRetry: () => void
}) {
  const { t } = useTranslation('statusPage')
  if (error instanceof ApiError && error.status === 501) {
    return (
      <p
        role="alert"
        className="rounded-lg border border-border bg-card p-4 text-sm"
      >
        {t('unavailable')}
      </p>
    )
  }
  return <LoadError error={error} onRetry={onRetry} />
}

function Loaded({ saved }: { saved: StatusPageSettings }) {
  const { t } = useTranslation('statusPage')
  const { t: kit } = useTranslation('settingsKit')
  const brand = useBrand()
  const { panel, open, close } = useSettingPanel()
  const wide = useMediaQuery('(min-width: 1280px)')
  const [draft, setDraft] = useState<Partial<StatusPageSettings> | null>(null)
  const [previewOpen, setPreviewOpen] = useState(false)
  const { values, ...hero } = useStatusRowValues(saved)
  const merged = { ...saved, ...draft }
  const active = panel && isStatusSettingId(panel) ? panel : null

  const items = STATUS_SETTINGS.map((e) => ({
    ...e,
    title: kit(`sp.${e.key}.title`),
    description: kit(`sp.${e.key}.desc`),
  }))
  const current = items.find((i) => i.id === active)

  const formProps = {
    settings: merged,
    onDraft: (patch: Partial<StatusPageSettings> | null) => {
      setDraft((d) => (patch ? { ...d, ...patch } : null))
    },
    onFixDomain: () => {
      setDraft(null)
      open('sp.domain')
    },
    preview: true,
  }

  function body(id: StatusSettingId) {
    switch (id) {
      case 'sp.publish':
        return (
          <div className="space-y-4">
            <PageBasicsForm {...formProps} />
            <StatusPasswordForm saved={saved} />
          </div>
        )
      case 'sp.branding':
        return <BrandingForm {...formProps} />
      case 'sp.domain':
        return <Domain />
      case 'sp.components':
        return (
          <div className="space-y-6">
            <Components />
            <ExtraPages />
          </div>
        )
      case 'sp.incidents':
        return <Incidents />
      case 'sp.subscribers':
        return <Subscribers />
      case 'sp.webhooks':
        return <Webhooks />
      case 'sp.links':
        return saved.enabled ? (
          <Links settings={saved} />
        ) : (
          <p className="pt-3 text-sm text-muted-foreground">
            {t('links.afterPublish')}
          </p>
        )
      case 'sp.uptime':
        return <Uptime />
    }
  }

  return (
    <div className="grid items-start gap-6 xl:grid-cols-[minmax(0,1fr)_22rem]">
      <div className="min-w-0 space-y-4">
        <StatusHero settings={saved} onOpen={open} {...hero} />
        <InPageSearch label={t('search')} items={items} onOpen={open} />
        {wide ? null : (
          <Button
            type="button"
            size="sm"
            variant="outline"
            onClick={() => {
              setPreviewOpen(true)
            }}
          >
            {t('preview.open')}
          </Button>
        )}
        {STATUS_SETTING_GROUPS.map((group) => (
          <section key={group} aria-labelledby={`sp-group-${group}`}>
            <h2
              id={`sp-group-${group}`}
              className="mb-1.5 text-xs font-semibold text-muted-foreground uppercase"
            >
              {t(`groupTitle.${group}`)}
            </h2>
            <div className="divide-y divide-border overflow-hidden rounded-lg border border-border bg-card">
              {items
                .filter((i) => i.group === group)
                .map((i) => (
                  <SettingIndexRow
                    key={i.id}
                    id={i.id}
                    title={i.title}
                    description={
                      i.id === 'sp.domain' && saved.custom_domain
                        ? saved.custom_domain
                        : i.description
                    }
                    value={values[i.id]}
                    onOpen={() => {
                      open(i.id)
                    }}
                  />
                ))}
            </div>
          </section>
        ))}
      </div>
      {wide ? (
        <aside className="sticky top-4 max-h-[calc(100dvh-2rem)] overflow-y-auto">
          <StatusLivePreview settings={merged} />
        </aside>
      ) : (
        <Sheet open={previewOpen} onOpenChange={setPreviewOpen}>
          <SheetContent side="bottom" className="overflow-y-auto">
            <SheetHeader>
              <SheetTitle>{t('preview.open')}</SheetTitle>
            </SheetHeader>
            <div className="px-4 pb-4">
              <StatusLivePreview settings={merged} />
            </div>
          </SheetContent>
        </Sheet>
      )}
      {active && current ? (
        <SettingSheet
          open
          wide={active === 'sp.components' || active === 'sp.webhooks'}
          onClose={() => {
            setDraft(null)
            close()
          }}
          settingId={active}
          commands={statusPageCommands(active, clientName(brand), {
            enabled: saved.enabled,
            title: saved.title,
            accent: saved.accent,
            host: saved.custom_domain,
          })}
          title={current.title}
          help={kit(`sp.${current.key}.help`)}
          value={values[active]}
        >
          {body(active)}
        </SettingSheet>
      ) : null}
    </div>
  )
}

// ref: fb9b82fcbdbb
