import { lazy, Suspense, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { PuzzleGlassIcon } from '@thesvg/ui-react'
import { EmptyState } from '@/components/ui/empty-state'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { ConfirmAction } from '@/components/ui/confirm-action'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Skeleton } from '@/components/ui/skeleton'
import { Switch } from '@/components/ui/switch'
import { toast } from '@/components/ui/toast'
import { useAbilities } from '@/hooks/useAbilities'
import { EngineMark } from '@/components/EngineMark'
import { LoadError } from '@/components/LoadError'
import {
  useDatabaseExtensions,
  useDisableDatabaseExtension,
  useEnableDatabaseExtension,
  type DatabaseExtension,
} from '../../queries/databaseExtensions'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { ClipReveal } from '@/components/ui/ClipReveal'

const CollationCard = lazy(() => import('../databaseCollation/CollationCard'))

function DisableControls({
  database,
  ext,
}: Readonly<{ database: string; ext: DatabaseExtension }>) {
  const { t } = useTranslation('dbExtensions')
  const { can } = useAbilities()
  const disable = useDisableDatabaseExtension(database)
  // A plain drop is refused while objects depend on it; the refusal names them.
  const [blocked, setBlocked] = useState<string | null>(null)

  return (
    <div className="flex flex-wrap items-center justify-end gap-2">
      <ConfirmAction
        title={t('disableTitle', { name: ext.name })}
        consequences={[t('disableConsequence')]}
        confirmLabel={t('disable')}
        pendingLabel={t('disabling')}
        pending={disable.isPending}
        error={blocked === null ? null : blocked}
        onOpenChange={() => {
          disable.reset()
          setBlocked(null)
        }}
        onConfirm={(close) => {
          disable.mutate(
            { ext: ext.name, cascade: false },
            {
              onSuccess: () => {
                toast.add({
                  title: t('disabled', { name: ext.name }),
                  type: 'success',
                })
                close()
              },
              onError: (e) => {
                setBlocked(e.message)
              },
            },
          )
        }}
        trigger={(open) => (
          <Button type="button" size="sm" variant="outline" onClick={open}>
            {t('disable')}
          </Button>
        )}
      />
      {can('write:sensitive') ? (
        <ConfirmAction
          title={t('cascadeTitle', { name: ext.name })}
          description={t('cascadeBody')}
          consequences={[t('cascadeConsequence'), t('cascadeIrreversible')]}
          confirmLabel={t('cascadeConfirm')}
          pendingLabel={t('disabling')}
          typedConfirm={ext.name}
          pending={disable.isPending}
          error={disable.isError ? disable.error.message : null}
          onOpenChange={() => {
            disable.reset()
          }}
          onConfirm={(close) => {
            disable.mutate(
              { ext: ext.name, cascade: true },
              {
                onSuccess: () => {
                  toast.add({
                    title: t('disabled', { name: ext.name }),
                    type: 'success',
                  })
                  close()
                },
              },
            )
          }}
          trigger={(open) => (
            <Button
              type="button"
              size="sm"
              variant="ghost"
              className="text-destructive"
              onClick={open}
            >
              {t('cascade')}
            </Button>
          )}
        />
      ) : null}
    </div>
  )
}

// Lists the extensions the PostgreSQL server ships and installs or drops them per database.
export function DatabaseExtensionsPanel({
  database,
  engine,
}: Readonly<{ database: string; engine: string }>) {
  const { t } = useTranslation('dbExtensions')
  const { can } = useAbilities()
  const isPostgres = engine === 'postgres'
  const list = useDatabaseExtensions(database, isPostgres)
  const enable = useEnableDatabaseExtension(database)
  const [query, setQuery] = useState('')
  const [onlyInstalled, setOnlyInstalled] = useState(false)
  const canWrite = can('write')

  const rows = useMemo(() => {
    const q = query.trim().toLowerCase()
    return (list.data ?? []).filter(
      (e) =>
        (!onlyInstalled || e.installed) &&
        (q === '' ||
          e.name.toLowerCase().includes(q) ||
          (e.comment ?? '').toLowerCase().includes(q)),
    )
  }, [list.data, query, onlyInstalled])
  const installedCount = (list.data ?? []).filter((e) => e.installed).length

  if (!isPostgres) {
    return <p className="text-sm text-muted-foreground">{t('postgresOnly')}</p>
  }

  return (
    <div className="space-y-4">
      <Suspense fallback={null}>
        <CollationCard database={database} />
      </Suspense>
      <Card>
        <CardHeader className="flex flex-row flex-wrap items-center gap-3">
          <EngineMark engine="postgres" className="size-5" />
          <CardTitle>{t('title')}</CardTitle>
          <Badge variant="muted">
            {t('installedCount', { count: installedCount })}
          </Badge>
        </CardHeader>
        <CardContent className="space-y-3">
          <div className="flex flex-wrap items-end gap-3">
            <div className="flex min-w-48 flex-1 flex-col gap-1">
              <Label htmlFor="db-ext-search">{t('search')}</Label>
              <Input
                id="db-ext-search"
                value={query}
                placeholder={t('searchPlaceholder')}
                onChange={(e) => {
                  setQuery(e.target.value)
                }}
              />
            </div>
            <div className="flex items-center gap-2 pb-2">
              <Switch
                id="db-ext-installed"
                checked={onlyInstalled}
                onCheckedChange={setOnlyInstalled}
              />
              <Label htmlFor="db-ext-installed">{t('onlyInstalled')}</Label>
            </div>
          </div>

          {list.isPending ? (
            <Skeleton className="h-40 w-full" />
          ) : list.isError ? (
            <LoadError error={list.error} onRetry={() => void list.refetch()} />
          ) : rows.length === 0 ? (
            <EmptyState
              compact
              icon={<PuzzleGlassIcon size="1.4em" />}
              title={t('empty')}
            />
          ) : (
            <ul className="divide-y rounded-md border">
              {rows.map((e) => (
                <li
                  key={e.name}
                  className="flex flex-wrap items-center gap-x-4 gap-y-1 px-3 py-2 text-sm"
                >
                  <TruncatedText
                    as="span"
                    text={e.name}
                    className="w-40 shrink-0 truncate font-mono font-medium"
                  />
                  <span className="w-28 shrink-0 text-xs text-muted-foreground">
                    {e.installed
                      ? t('versionInstalled', {
                          version: e.installed_version ?? e.default_version,
                        })
                      : t('versionDefault', { version: e.default_version })}
                  </span>
                  <span className="min-w-0 flex-1 truncate text-xs text-muted-foreground">
                    <ClipReveal text={e.comment} />
                    {e.comment}
                  </span>
                  {e.installed ? (
                    <Badge variant="success">{t('installed')}</Badge>
                  ) : null}
                  {canWrite ? (
                    e.installed ? (
                      <DisableControls database={database} ext={e} />
                    ) : (
                      <Button
                        type="button"
                        size="sm"
                        disabled={enable.isPending}
                        aria-label={t('enableLabel', { name: e.name })}
                        onClick={() => {
                          enable.mutate(e.name, {
                            onSuccess: () => {
                              toast.add({
                                title: t('enabled', { name: e.name }),
                                type: 'success',
                              })
                            },
                          })
                        }}
                      >
                        {t('enable')}
                      </Button>
                    )
                  ) : null}
                </li>
              ))}
            </ul>
          )}
          {enable.isError ? (
            <p role="alert" className="text-sm text-destructive">
              {enable.error.message}
            </p>
          ) : null}
        </CardContent>
      </Card>
    </div>
  )
}

// ref: b70fc685e484
