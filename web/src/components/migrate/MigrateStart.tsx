import { lazy, Suspense, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { BrandIcon } from '../BrandIcon'
import { HelpLink } from '../HelpLink'
import {
  MIGRATE_SOURCES,
  SOURCE_DOCS,
  SOURCE_MARKS,
  isDirectSource,
  isWizardSource,
  type MigrateSource,
} from '../../lib/migrateSources'

const AppImportWizard = lazy(() =>
  import('../AppImportWizard').then((m) => ({ default: m.AppImportWizard })),
)
const PlatformImportCard = lazy(() =>
  import('../PlatformImportCard').then((m) => ({
    default: m.PlatformImportCard,
  })),
)
const MigrationHub = lazy(() =>
  import('../MigrationHub').then((m) => ({ default: m.MigrationHub })),
)

const API_SOURCES: readonly MigrateSource[] = ['coolify', 'dokploy', 'caprover']

function Databases() {
  const { t } = useTranslation('migration')
  return (
    <div className="space-y-4">
      <div className="space-y-1">
        <h2 className="text-base font-semibold">{t('title')}</h2>
        <p className="text-sm text-muted-foreground">{t('description')}</p>
      </div>
      <MigrationHub />
    </div>
  )
}

type OtherWay = 'platform' | 'databases'

function OtherWays({ api }: { api: 'coolify' | 'dokploy' | 'caprover' }) {
  const { t } = useTranslation('migrate')
  const { t: tm } = useTranslation('migration')
  const [open, setOpen] = useState<OtherWay | null>(null)
  const ways = [
    { id: 'platform', label: tm('platformImport.connectTitle') },
    { id: 'databases', label: t('start.source.databases') },
  ] as const
  return (
    <div className="space-y-3">
      <h3 className="text-sm font-medium">{t('start.otherWays')}</h3>
      <div className="flex flex-wrap gap-2">
        {ways.map((w) => (
          <Button
            key={w.id}
            type="button"
            size="sm"
            variant="outline"
            aria-expanded={open === w.id}
            onClick={() => setOpen((cur) => (cur === w.id ? null : w.id))}
          >
            {w.label}
          </Button>
        ))}
      </div>
      {open === 'platform' ? (
        <PlatformImportCard key={api} initialPlatform={api} />
      ) : null}
      {open === 'databases' ? <Databases /> : null}
    </div>
  )
}

function SourceTool({ source }: { source: MigrateSource }) {
  if (isDirectSource(source)) {
    return <PlatformImportCard key={source} initialPlatform={source} />
  }
  if (!isWizardSource(source)) return <Databases />
  const api = API_SOURCES.find((s) => s === source)
  return (
    <div className="space-y-4">
      <AppImportWizard key={source} source={source} />
      {api === 'coolify' || api === 'dokploy' || api === 'caprover' ? (
        <OtherWays key={api} api={api} />
      ) : null}
    </div>
  )
}

/** MigrateStart asks where the user is coming from, then shows that source's tool. */
export function MigrateStart({
  source,
  onPick,
}: {
  source: MigrateSource | undefined
  onPick: (s: MigrateSource) => void
}) {
  const { t } = useTranslation('migrate')
  return (
    <div className="space-y-4">
      <div className="space-y-1">
        <h2 className="text-base font-semibold">{t('start.title')}</h2>
        <p className="text-sm text-muted-foreground">
          {t('start.description')}
        </p>
      </div>
      <ul className="grid gap-2 sm:grid-cols-3 lg:grid-cols-4">
        {MIGRATE_SOURCES.map((s) => (
          <li key={s}>
            <Button
              type="button"
              variant={source === s ? 'default' : 'outline'}
              aria-pressed={source === s}
              className="h-auto w-full justify-start gap-3 py-3"
              onClick={() => onPick(s)}
            >
              <BrandIcon name={SOURCE_MARKS[s]} className="size-5 shrink-0" />
              <span className="truncate" title={t(`start.source.${s}`)}>
                {t(`start.source.${s}`)}
              </span>
            </Button>
          </li>
        ))}
      </ul>
      {source && SOURCE_DOCS[source] ? (
        <HelpLink
          variant="inline"
          path={`/migrate-from-${SOURCE_DOCS[source]}`}
          label={t('start.docs', { name: t(`start.source.${source}`) })}
        />
      ) : null}
      {source ? (
        <Suspense fallback={<Skeleton className="h-40 w-full rounded-lg" />}>
          <SourceTool source={source} />
        </Suspense>
      ) : null}
    </div>
  )
}

// ref: 0d32ecb94f24
