import { useState } from 'react'
import { Button } from '@/components/ui/button'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  CircleCheckGlassIcon,
  CircleGlassIcon,
  XGlassIcon,
} from '@thesvg/ui-react'
import type { AppDetail } from '../../types/appDetail'
import type { DeployAttempt } from '../../types/deployAttempt'
import { SegmentMeter } from '../account/AccountCardStates'
import { OverviewSuggestions } from './OverviewSuggestions'
import { computeSetup, type SuggestionDescriptor } from './suggestions'

const TARGET = {
  domain: '/apps/$name/domains',
  health: '/apps/$name/health',
  git: '/apps/$name/source',
  limits: '/apps/$name/resources',
} as const

/** Compact strip for setup extras: the next step stays visible, the rest on demand. */
export function RecommendedSetup({
  app,
  hasGitSource,
  imageDeployed,
  descriptors,
  dismissSuggestion,
  latest,
  onHide,
}: {
  app: AppDetail
  hasGitSource: boolean
  imageDeployed: boolean
  descriptors: SuggestionDescriptor[]
  dismissSuggestion: (id: string) => void
  latest?: DeployAttempt
  onHide: () => void
}) {
  useTranslation('overviewSuggestions', { useSuspense: false })
  const { t } = useTranslation('appAccess')
  const { t: tList } = useTranslation('backupPlaces')
  const [open, setOpen] = useState(false)
  const { items, done } = computeSetup({ app, hasGitSource, imageDeployed })
  const next = items.find((i) => !i.done)
  return (
    <section aria-label={t('setup.title')} className="glinr-surface-raised">
      <div className="flex flex-wrap items-center justify-between gap-3 px-4 py-3 text-sm">
        <span className="font-medium">{t('setup.title')}</span>
        <span className="flex items-center gap-2 text-muted-foreground">
          <SegmentMeter
            value={done}
            total={items.length}
            tone={done === items.length ? 'success' : 'accent'}
            className="h-1.5 w-12"
          />
          {t('setup.progress', { done, total: items.length })}
        </span>
        <span className="ml-auto flex flex-wrap items-center gap-2">
          {next ? (
            <Button
              size="sm"
              render={<Link to={TARGET[next.id]} params={{ name: app.name }} />}
            >
              {next.label}
            </Button>
          ) : null}
          <Button
            type="button"
            size="sm"
            variant="outline"
            aria-expanded={open}
            onClick={() => setOpen((v) => !v)}
          >
            {open
              ? tList('showLess')
              : tList('showAll', { total: items.length })}
          </Button>
        </span>
      </div>
      <div
        hidden={!open}
        className="space-y-3 border-t border-border px-4 py-3"
      >
        <ul className="grid gap-1">
          {items.map((i) => (
            <li key={i.id}>
              {i.done ? (
                <span className="flex items-center gap-2 py-1 text-muted-foreground line-through">
                  <CircleCheckGlassIcon
                    className="size-5 text-tone-success"
                    aria-hidden="true"
                  />
                  {i.label}
                </span>
              ) : (
                <Link
                  to={TARGET[i.id]}
                  params={{ name: app.name }}
                  className="flex items-center gap-2 rounded-md py-1 hover:bg-muted"
                >
                  <CircleGlassIcon className="size-5" aria-hidden="true" />
                  {i.label}
                </Link>
              )}
            </li>
          ))}
        </ul>
        <OverviewSuggestions
          app={app}
          descriptors={descriptors}
          dismiss={dismissSuggestion}
          latest={latest}
        />
        <button
          type="button"
          onClick={onHide}
          className="flex items-center gap-1 text-xs text-muted-foreground hover:text-foreground"
        >
          <XGlassIcon className="size-4.5" aria-hidden="true" />
          {t('setup.hide')}
        </button>
      </div>
    </section>
  )
}
