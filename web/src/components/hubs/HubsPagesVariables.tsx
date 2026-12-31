import { LoadError } from '@/components/LoadError'
import { useState } from 'react'
import {
  useMutation,
  useQueries,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { BracesGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button, buttonVariants } from '@/components/ui/button'
import { EmptyState } from '@/components/ui/empty-state'
import { EmptyNextAction } from '@/components/EmptyNextAction'
import { Input } from '@/components/ui/input'
import { PageTemplate } from '@/components/shell/PageTemplate'
import {
  environmentEnvQueryKey,
  fetchEnvironmentEnv,
  setEnvironmentEnv,
} from '@/queries/environmentEnv'
import { environmentListQueryOptions } from '@/queries/environments'
import { organizationListQueryOptions } from '@/queries/organizations'
import { projectListQueryOptions } from '@/queries/projects'
import {
  fetchSharedEnvAll,
  setSharedEnvSecret,
  sharedEnvKeys,
  type SharedEnvScope,
  type SharedEnvVar,
} from '@/queries/sharedEnv'
import {
  compareKeys,
  matches,
  useHashTarget,
  type KeyRow,
  type ScopeKeys,
} from './HubsPagesFind'

const LINK = buttonVariants({ variant: 'outline', size: 'sm' })
const ROW =
  'flex flex-wrap items-center justify-between gap-2 rounded-md border border-border px-3 py-2'
const CHIP =
  'inline-flex items-center gap-1 rounded-md border px-2 py-0.5 text-xs'

// Only key names and the secret flag leave the query; values are dropped here.
function keyMap(vars: SharedEnvVar[]): ReadonlyMap<string, boolean> {
  return new Map(vars.map((v) => [v.key, v.secret]))
}

function envAll(scope: SharedEnvScope, id: string) {
  return {
    queryKey: sharedEnvKeys.list(scope, id),
    queryFn: () => fetchSharedEnvAll(scope, id),
    select: keyMap,
  }
}

export function VariablesHub() {
  const { t } = useTranslation('hubs', { keyPrefix: 'variables' })
  const { t: f } = useTranslation('hubsFind', { keyPrefix: 'variables' })
  const [query, setQuery] = useState('')
  const [gapsOnly, setGapsOnly] = useState(false)
  const orgs = useQuery(organizationListQueryOptions())
  const projects = useQuery(projectListQueryOptions())
  const orgList = orgs.data ?? []
  const projectList = projects.data ?? []
  const orgEnvs = useQueries({
    queries: orgList.map((o) => envAll('organization', o.id)),
  })
  const environments = useQueries({
    queries: projectList.map((p) => environmentListQueryOptions(p.id)),
  })
  const projectEnvs = useQueries({
    queries: projectList.map((p) => envAll('project', p.id)),
  })
  const envIds = environments.flatMap((q) => q.data?.map((e) => e.id) ?? [])
  const envEnvs = useQueries({
    queries: envIds.map((id) => envAll('environment', id)),
  })
  const orgKeys = new Map(orgList.map((o, i) => [o.id, orgEnvs[i]]))
  const envKeys = new Map(envIds.map((id, i) => [id, envEnvs[i]]))

  const groups = projectList.map((p, i) => {
    const org = p.org_id ? orgKeys.get(p.org_id) : undefined
    const project: ScopeKeys = {
      id: p.id,
      name: p.name,
      keys: projectEnvs[i]?.data ?? null,
    }
    const envs: ScopeKeys[] = (environments[i]?.data ?? []).map((e) => ({
      id: e.id,
      name: e.name,
      keys: envKeys.get(e.id)?.data ?? null,
    }))
    const rows = compareKeys(
      p.org_id ? { id: p.org_id, name: '', keys: org?.data ?? null } : null,
      project,
      envs,
    )
    return {
      project,
      rows,
      shown: rows.filter(
        (r) => (!gapsOnly || r.gaps > 0) && matches(query, r.key, p.name),
      ),
      gaps: rows.reduce((n, r) => n + r.gaps, 0),
      failed: Boolean(
        projectEnvs[i]?.isError ||
        environments[i]?.isError ||
        org?.isError ||
        envs.some((e) => envKeys.get(e.id)?.isError),
      ),
    }
  })
  const total = groups.reduce((n, g) => n + g.gaps, 0)
  const visible =
    gapsOnly || query.trim() !== ''
      ? groups.filter(
          (g) =>
            g.shown.length > 0 || (!gapsOnly && matches(query, g.project.name)),
        )
      : groups

  const count = (n: number | undefined, failed: boolean | undefined) =>
    failed
      ? f('unavailable')
      : n === undefined
        ? t('count.unknown')
        : t('count.vars', { count: n })

  return (
    <PageTemplate title={t('page.title')} description={t('page.description')}>
      <div className="space-y-6">
        <div role="search" className="flex flex-wrap items-center gap-2">
          <Input
            type="search"
            className="min-w-0 flex-1 sm:max-w-xs"
            aria-label={f('search')}
            placeholder={f('search')}
            value={query}
            onChange={(e) => {
              setQuery(e.target.value)
            }}
          />
          <Button
            variant={gapsOnly ? 'default' : 'outline'}
            size="sm"
            aria-pressed={gapsOnly}
            onClick={() => {
              setGapsOnly((v) => !v)
            }}
          >
            {f('gapsOnly')}
          </Button>
          <span role="status">
            {total > 0 ? (
              <Badge variant="warning">{f('gaps', { count: total })}</Badge>
            ) : null}
          </span>
        </div>
        {projects.isError && !projects.data ? (
          <LoadError
            error={projects.error}
            onRetry={() => void projects.refetch()}
          />
        ) : null}
        {gapsOnly ? null : (
          <section aria-labelledby="vars-org" className="space-y-2">
            <h2 id="vars-org" className="text-sm font-medium">
              {t('org.title')}
            </h2>
            {orgs.isError && !orgs.data ? (
              <LoadError
                error={orgs.error}
                onRetry={() => void orgs.refetch()}
              />
            ) : orgList.length === 0 ? (
              <EmptyState
                compact
                icon={<BracesGlassIcon className="size-6" />}
                title={t('org.empty.title')}
                description={t('org.empty.description')}
                action={<EmptyNextAction next="organizations" />}
              />
            ) : (
              <ul className="space-y-2">
                {orgList.map((o, i) => {
                  const keys = [...(orgEnvs[i]?.data?.keys() ?? [])].sort()
                  const found = keys.filter((k) => matches(query, k, o.name))
                  if (found.length === 0 && !matches(query, o.name)) return null
                  return (
                    <li key={o.id} className={ROW}>
                      <span className="min-w-0 text-sm break-words">
                        {o.name}
                      </span>
                      <span className="flex items-center gap-3">
                        <span className="text-sm text-muted-foreground">
                          {count(orgEnvs[i]?.data?.size, orgEnvs[i]?.isError)}
                        </span>
                        <Link
                          to="/organizations/$id"
                          params={{ id: o.id }}
                          className={LINK}
                        >
                          {t('open')}
                        </Link>
                      </span>
                      {found.length > 0 ? (
                        <ul className="flex w-full flex-wrap gap-1">
                          {found.map((k) => (
                            <li
                              key={k}
                              className={`${CHIP} border-border font-mono break-all`}
                            >
                              {k}
                            </li>
                          ))}
                        </ul>
                      ) : null}
                    </li>
                  )
                })}
              </ul>
            )}
          </section>
        )}
        <section aria-labelledby="vars-project" className="space-y-2">
          <h2 id="vars-project" className="text-sm font-medium">
            {t('project.title')}
          </h2>
          {projectList.length === 0 ? (
            <EmptyState
              compact
              icon={<BracesGlassIcon className="size-6" />}
              title={t('project.empty.title')}
              description={t('project.empty.description')}
              action={<EmptyNextAction next="projects" />}
            />
          ) : visible.length === 0 ? (
            <p className="text-sm text-muted-foreground">{f('noMatch')}</p>
          ) : (
            <ul className="space-y-3">
              {visible.map((g) => (
                <li key={g.project.id} className="space-y-1.5">
                  <div className={`${ROW} bg-muted/40`}>
                    <h3 className="min-w-0 text-sm font-medium break-words">
                      {g.project.name}
                    </h3>
                    <span className="flex items-center gap-3">
                      <span className="text-sm text-muted-foreground">
                        {count(g.project.keys?.size, g.failed)}
                      </span>
                      <Link
                        to="/projects/$id"
                        params={{ id: g.project.id }}
                        className={LINK}
                      >
                        {t('open')}
                      </Link>
                    </span>
                  </div>
                  {g.shown.length > 0 ? (
                    <ul className="space-y-1.5 pl-2 sm:pl-4">
                      {g.shown.map((r) => (
                        <VariableRow
                          key={r.key}
                          projectId={g.project.id}
                          row={r}
                        />
                      ))}
                    </ul>
                  ) : null}
                </li>
              ))}
            </ul>
          )}
          <p className="text-sm text-muted-foreground">
            {t('project.environments')}
          </p>
        </section>
        <section aria-labelledby="vars-apps" className="space-y-2">
          <h2 id="vars-apps" className="text-sm font-medium">
            {t('apps.title')}
          </h2>
          <div className={ROW}>
            <span className="text-sm text-muted-foreground">
              {t('apps.note')}
            </span>
            <Link to="/apps" className={LINK}>
              {t('apps.open')}
            </Link>
          </div>
        </section>
      </div>
    </PageTemplate>
  )
}

function VariableRow({ projectId, row }: { projectId: string; row: KeyRow }) {
  const { t } = useTranslation('hubsFind', { keyPrefix: 'variables' })
  const id = `var-${projectId}-${row.key}`
  const { attach, active } = useHashTarget(id)
  const [adding, setAdding] = useState<{ id: string; name: string } | null>(
    null,
  )
  return (
    <li
      id={id}
      ref={attach}
      tabIndex={-1}
      aria-current={active ? 'location' : undefined}
      className={`${ROW} justify-start outline-none ${
        row.gaps > 0 ? 'border-tone-warning-border' : ''
      } ${active ? 'ring-2 ring-ring' : ''}`}
    >
      <a
        href={`#${id}`}
        aria-label={t('linkTo', { key: row.key })}
        className="min-w-0 font-mono text-sm break-all hover:underline focus-visible:outline-2 focus-visible:outline-ring"
      >
        {row.key}
      </a>
      {row.secret ? <Badge variant="muted">{t('secret')}</Badge> : null}
      <ul className="flex flex-wrap gap-1 sm:ml-auto">
        {row.organization ? (
          <li className={`${CHIP} border-border`}>{t('fromOrg')}</li>
        ) : null}
        {row.project ? (
          <li className={`${CHIP} border-border`}>{t('fromProject')}</li>
        ) : null}
        {row.cells.map((c) => (
          <li key={c.id}>
            {c.state === 'missing' ? (
              <button
                type="button"
                className={`${CHIP} border-tone-warning-border bg-tone-warning-soft text-tone-warning focus-visible:outline-2 focus-visible:outline-ring`}
                aria-label={t('addTo', { key: row.key, env: c.name })}
                aria-expanded={adding?.id === c.id}
                onClick={() => {
                  setAdding(c)
                }}
              >
                {t('missing', { env: c.name })}
              </button>
            ) : (
              <span
                className={`${CHIP} border-border ${
                  c.state === 'inherited' ? 'text-muted-foreground' : ''
                }`}
              >
                {t(c.state, { env: c.name })}
              </span>
            )}
          </li>
        ))}
      </ul>
      {adding &&
      row.cells.some((c) => c.id === adding.id && c.state === 'missing') ? (
        <AddValue
          key={adding.id}
          envId={adding.id}
          envName={adding.name}
          varKey={row.key}
          secret={row.secret}
          onClose={() => {
            setAdding(null)
          }}
        />
      ) : null}
    </li>
  )
}

function AddValue({
  envId,
  envName,
  varKey,
  secret,
  onClose,
}: {
  envId: string
  envName: string
  varKey: string
  secret: boolean
  onClose: () => void
}) {
  const { t } = useTranslation('hubsFind', { keyPrefix: 'variables' })
  const queryClient = useQueryClient()
  const [value, setValue] = useState('')
  const [asSecret, setAsSecret] = useState(secret)
  const save = useMutation({
    meta: { errorToast: false },
    mutationFn: async () => {
      if (asSecret) {
        await setSharedEnvSecret('environment', envId, { key: varKey, value })
        return
      }
      // Plain PUT replaces the whole set, so merge onto a fresh read.
      const current = await fetchEnvironmentEnv(envId)
      await setEnvironmentEnv(envId, { ...current, [varKey]: value })
    },
    onSuccess: async () => {
      await Promise.all([
        queryClient.invalidateQueries({
          queryKey: sharedEnvKeys.list('environment', envId),
        }),
        queryClient.invalidateQueries({
          queryKey: environmentEnvQueryKey(envId),
        }),
      ])
      onClose()
    },
  })
  return (
    <form
      className="flex w-full flex-wrap items-center gap-2"
      onSubmit={(e) => {
        e.preventDefault()
        save.mutate()
      }}
      onKeyDown={(e) => {
        if (e.key === 'Escape') onClose()
      }}
    >
      <Input
        autoFocus
        type={asSecret ? 'password' : 'text'}
        autoComplete="off"
        spellCheck={false}
        className="min-w-0 flex-1 font-mono"
        aria-label={t('value', { key: varKey, env: envName })}
        placeholder={t('value', { key: varKey, env: envName })}
        value={value}
        onChange={(e) => {
          setValue(e.target.value)
        }}
      />
      <label className="flex items-center gap-1.5 text-sm">
        <input
          type="checkbox"
          checked={asSecret}
          disabled={secret}
          onChange={(e) => {
            setAsSecret(e.target.checked)
          }}
        />
        {t('secret')}
      </label>
      <Button type="submit" size="sm" disabled={!value || save.isPending}>
        {save.isPending ? t('saving') : t('save')}
      </Button>
      <Button type="button" size="sm" variant="ghost" onClick={onClose}>
        {t('cancel')}
      </Button>
      {save.isError ? (
        <p role="alert" className="w-full text-sm text-destructive">
          {save.error.message}
        </p>
      ) : null}
    </form>
  )
}

// ref: b7434181c5cb
