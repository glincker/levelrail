import { useState } from 'react'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { useTranslation } from 'react-i18next'
import {
  ArrowRightGlassIcon,
  CloudGlassIcon,
  ServerGlassIcon,
} from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { BrandIcon } from '@/components/BrandIcon'
import { LoadError } from '../LoadError'
import { useAppListOptional } from '../../queries/apps'
import { useBackupTargetsOptional } from '../../queries/backupTargets'
import { useDatabases } from '../../queries/databases'
import { useNodeListOptional } from '../../queries/nodes'
import type { CoverageRow, CoverageTarget } from '../../types/backupCoverage'
import {
  buildPlaceViews,
  type CopySite,
  type CopyView,
  type Exposure,
  type Placement,
  type PlaceView,
} from './copyPlaces'
import { rowKey, rowLabel } from './coverageHelpers'

const PREVIEW_ROWS = 8

const SITE_VARIANT: Record<CopySite, 'success' | 'warning' | 'muted'> = {
  offsite: 'success',
  otherServer: 'muted',
  unknown: 'muted',
  same: 'warning',
}

const EXPOSURE_VARIANT: Record<
  Exposure,
  'success' | 'warning' | 'destructive'
> = {
  several: 'success',
  onlyOne: 'warning',
  noCopy: 'destructive',
  onlyHere: 'destructive',
}

function ProviderMark({ provider }: { provider?: string }) {
  if (provider === 'r2') {
    return <BrandIcon name="cloudflare" mono className="size-4 shrink-0" />
  }
  if (provider === 'aws') {
    return <BrandIcon name="aws" mono className="size-4 shrink-0" />
  }
  return provider === 'local' ? (
    <ServerGlassIcon className="size-4 shrink-0" aria-hidden="true" />
  ) : (
    <CloudGlassIcon className="size-4 shrink-0" aria-hidden="true" />
  )
}

function Copy({ copy }: { copy: CopyView }) {
  const { t } = useTranslation('backupPlaces')
  return (
    <li className="flex flex-wrap items-center gap-1.5 rounded-md border border-border px-2 py-1">
      <ProviderMark provider={copy.provider} />
      <span className="font-medium">{copy.name ?? t('unknownTarget')}</span>
      {copy.region ? (
        <span className="text-muted-foreground">{copy.region}</span>
      ) : null}
      <Badge variant={SITE_VARIANT[copy.site]}>{t(`site.${copy.site}`)}</Badge>
      {copy.status === 'succeeded' ? null : (
        <Badge variant="muted">{t(`status.${copy.status}`)}</Badge>
      )}
    </li>
  )
}

function Item({ view }: { view: PlaceView }) {
  const { t } = useTranslation('backupPlaces')
  const label = rowLabel(view.row)
  return (
    <li
      aria-label={label}
      className="flex flex-wrap items-center gap-2 border-b border-border px-3 py-2 text-xs last:border-b-0"
    >
      <TruncatedText className="w-40 text-sm font-medium" text={label} />
      <span className="flex flex-wrap items-center gap-1.5 rounded-md bg-muted px-2 py-1">
        <ServerGlassIcon className="size-4 shrink-0" aria-hidden="true" />
        <span className="sr-only">{t('dataOn')}</span>
        <span className="font-medium">
          {view.server.name ?? t('unknownServer')}
        </span>
        {view.server.region ? (
          <span className="text-muted-foreground">{view.server.region}</span>
        ) : null}
      </span>
      <ArrowRightGlassIcon className="size-4 shrink-0" aria-hidden="true" />
      {view.copies.length > 0 ? (
        <ul aria-label={t('copiesLabel')} className="flex flex-wrap gap-1.5">
          {view.copies.map((copy) => (
            <Copy key={copy.key} copy={copy} />
          ))}
        </ul>
      ) : (
        <span className="rounded-md border border-dashed border-border px-2 py-1 text-muted-foreground">
          {t('noCopyYet')}
        </span>
      )}
      <Badge variant={EXPOSURE_VARIANT[view.exposure]} className="ml-auto">
        {t(`exposure.${view.exposure}`)}
      </Badge>
    </li>
  )
}

/** CopyPlacesSection draws which server holds each resource and where its copies are. */
export function CopyPlacesSection({
  rows,
  targets,
}: {
  rows: CoverageRow[]
  targets: CoverageTarget[]
}) {
  const { t } = useTranslation('backupPlaces')
  const [showAll, setShowAll] = useState(false)
  const databases = useDatabases()
  const apps = useAppListOptional()
  const nodes = useNodeListOptional()
  const details = useBackupTargetsOptional()

  const placements = new Map<string, Placement>()
  for (const db of databases.data ?? []) {
    placements.set(`database:${db.name}`, db)
  }
  for (const app of apps.data ?? []) {
    placements.set(`volume:${app.name}`, app)
  }
  const views = buildPlaceViews({
    rows,
    targets,
    details: details.data ?? [],
    nodes: nodes.data ?? [],
    placements,
  })
  const failed = [databases, apps].filter((q) => q.isError)
  if (failed.length === 0 && views.length === 0) return null

  return (
    <section
      aria-labelledby="copy-places-title"
      className="rounded-lg border border-border"
    >
      <div className="border-b border-border px-3 py-2">
        <h2 id="copy-places-title" className="text-sm font-semibold">
          {t('title')}
        </h2>
        <p className="text-xs text-muted-foreground">{t('hint')}</p>
      </div>
      {failed.length > 0 ? (
        <div className="p-3">
          <LoadError
            error={failed[0]?.error}
            onRetry={() => {
              for (const q of failed) void q.refetch()
            }}
          />
        </div>
      ) : null}
      <ul>
        {(failed.length > 0
          ? []
          : showAll
            ? views
            : views.slice(0, PREVIEW_ROWS)
        ).map((view) => (
          <Item key={rowKey(view.row)} view={view} />
        ))}
      </ul>
      {failed.length === 0 && views.length > PREVIEW_ROWS ? (
        <div className="border-t border-border px-3 py-1">
          <Button
            size="sm"
            variant="ghost"
            aria-expanded={showAll}
            onClick={() => {
              setShowAll(!showAll)
            }}
          >
            {showAll ? t('showLess') : t('showAll', { total: views.length })}
          </Button>
        </div>
      ) : null}
    </section>
  )
}

// ref: ec8aab0c9d04
