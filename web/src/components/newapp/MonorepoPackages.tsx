import { lazy, Suspense, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from '@tanstack/react-router'
import { useQueryClient } from '@tanstack/react-query'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Label } from '@/components/ui/label'
import { appKeys } from '../../queries/apps'
import type { WorkspacePackage } from '../../queries/importAnalyze'
import {
  analyzePackage,
  createPackageApp,
  packageMissingEnv,
  type PackageAppState,
} from '../../lib/packageApps'
import { ApplyStepError } from '../../lib/newApp'
import type { GitRepoSourceValue } from '../GitRepoSourcePicker'

const PackageEnvFields = lazy(() => import('./PackageEnvFields'))

/** Waiting on the operator's values, on the first try or after a failure. */
function asksEnv(st: PackageAppState | undefined): boolean {
  if (!st?.needs?.length || st.appCreated) return false
  return st.status === 'needsEnv' || st.status === 'failed'
}

/**
 * Workspace packages found in a monorepo: create one app per selected
 * package, or configure a single one through the stepper.
 */
export function MonorepoPackages({
  packages,
  source,
  onPick,
}: {
  packages: WorkspacePackage[]
  source: GitRepoSourceValue
  onPick: (pkg: WorkspacePackage) => void
}) {
  const { t } = useTranslation('newApp')
  const queryClient = useQueryClient()
  const [selected, setSelected] = useState<Set<string>>(new Set())
  const [state, setState] = useState<Record<string, PackageAppState>>({})
  const [busy, setBusy] = useState(false)
  // Typed values stay here only: they may be secrets.
  const [values, setValues] = useState<Record<string, Record<string, string>>>(
    {},
  )

  const patch = (dir: string, next: PackageAppState) => {
    setState((prev) => ({ ...prev, [dir]: next }))
  }

  const actionable = packages.filter((pkg) => {
    const st = state[pkg.dir]
    return (
      selected.has(pkg.dir) &&
      st?.status !== 'done' &&
      !st?.appCreated &&
      !asksEnv(st)
    )
  })

  async function create(pkg: WorkspacePackage, prev: PackageAppState) {
    patch(pkg.dir, { ...prev, status: 'creating', message: undefined })
    try {
      const analysis = prev.analysis ?? (await analyzePackage(source, pkg))
      const res = await createPackageApp(source, pkg, analysis, values[pkg.dir])
      setValues((all) => ({ ...all, [pkg.dir]: {} }))
      patch(pkg.dir, {
        status: 'done',
        appName: res.appName,
        deployId: res.deployId,
      })
    } catch (err) {
      const appCreated = err instanceof ApplyStepError && err.appCreated
      patch(pkg.dir, {
        ...prev,
        status: 'failed',
        appCreated,
        appName: appCreated ? prev.analysis?.name.value : undefined,
        message: err instanceof Error ? err.message : String(err),
      })
    }
  }

  async function createOne(pkg: WorkspacePackage) {
    setBusy(true)
    await create(pkg, state[pkg.dir] ?? { status: 'idle' })
    void queryClient.invalidateQueries({ queryKey: appKeys.list() })
    setBusy(false)
  }

  async function createAll() {
    setBusy(true)
    // Analyze everything first, so the questions show up before the builds.
    const ready: [WorkspacePackage, PackageAppState][] = []
    for (const pkg of actionable) {
      let analysis = state[pkg.dir]?.analysis
      try {
        if (!analysis) {
          patch(pkg.dir, { status: 'analyzing' })
          analysis = await analyzePackage(source, pkg)
        }
      } catch (err) {
        patch(pkg.dir, {
          status: 'failed',
          message: err instanceof Error ? err.message : String(err),
        })
        continue
      }
      const needs = packageMissingEnv(analysis)
      if (needs.length > 0) {
        patch(pkg.dir, { status: 'needsEnv', analysis, needs })
      } else {
        ready.push([pkg, { status: 'idle', analysis }])
      }
    }
    for (const [pkg, st] of ready) await create(pkg, st)
    void queryClient.invalidateQueries({ queryKey: appKeys.list() })
    setBusy(false)
  }

  return (
    <section className="space-y-3" aria-labelledby="f-packages">
      <h3 id="f-packages" className="text-sm font-semibold">
        {t('packages.title')}
      </h3>
      <p className="text-xs text-muted-foreground">{t('packages.hint')}</p>
      <ul className="divide-y divide-border rounded-md border border-border">
        {packages.map((pkg) => {
          const st = state[pkg.dir] ?? { status: 'idle' }
          const id = `pkg-${pkg.dir}`
          return (
            <li key={pkg.dir} className="space-y-1 px-3 py-2">
              <div className="flex flex-wrap items-center gap-3">
                <Checkbox
                  id={id}
                  checked={selected.has(pkg.dir)}
                  disabled={busy || st.status === 'done'}
                  onCheckedChange={(v) => {
                    setSelected((prev) => {
                      const next = new Set(prev)
                      if (v === true) next.add(pkg.dir)
                      else next.delete(pkg.dir)
                      return next
                    })
                  }}
                />
                <Label
                  htmlFor={id}
                  className="min-w-0 flex-1 flex-col items-start"
                >
                  <span className="font-medium">{pkg.name}</span>
                  <span className="font-mono text-xs text-muted-foreground">
                    {pkg.dir}
                  </span>
                </Label>
                {pkg.dockerfile ? (
                  <Badge variant="muted">{t('packages.dockerfile')}</Badge>
                ) : null}
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  disabled={busy}
                  onClick={() => {
                    onPick(pkg)
                  }}
                >
                  {t('packages.configure')}
                </Button>
              </div>
              {st.status === 'analyzing' ? (
                <p className="text-xs text-muted-foreground" role="status">
                  {t('packages.analyzing')}
                </p>
              ) : null}
              {st.status === 'creating' ? (
                <p className="text-xs text-muted-foreground" role="status">
                  {t('packages.creating')}
                </p>
              ) : null}
              {st.status === 'done' && st.appName && st.deployId ? (
                <p className="text-xs">
                  <Link
                    className="underline underline-offset-2"
                    to="/apps/$name/deploys/$deployId/logs"
                    params={{ name: st.appName, deployId: st.deployId }}
                  >
                    {t('packages.open', { name: st.appName })}
                  </Link>
                </p>
              ) : null}
              {st.status === 'failed' ? (
                <Alert variant="destructive">
                  <AlertDescription>{st.message}</AlertDescription>
                </Alert>
              ) : null}
              {st.appCreated && st.appName ? (
                <p className="text-xs">
                  <Link
                    className="underline underline-offset-2"
                    to="/apps/$name"
                    params={{ name: st.appName }}
                  >
                    {t('review.openApp')}
                  </Link>
                </p>
              ) : null}
              {asksEnv(st) && selected.has(pkg.dir) ? (
                <Suspense fallback={null}>
                  <PackageEnvFields
                    pkg={pkg}
                    analysis={st.analysis}
                    needs={st.needs ?? []}
                    values={values[pkg.dir] ?? {}}
                    busy={busy}
                    onChange={(key, value) => {
                      setValues((all) => ({
                        ...all,
                        [pkg.dir]: { ...all[pkg.dir], [key]: value },
                      }))
                    }}
                    onCreate={() => {
                      void createOne(pkg)
                    }}
                  />
                </Suspense>
              ) : null}
            </li>
          )
        })}
      </ul>
      <Button
        type="button"
        disabled={busy || actionable.length === 0}
        onClick={() => {
          void createAll()
        }}
      >
        {busy
          ? t('packages.creatingAll')
          : t('packages.createSelected', { count: actionable.length })}
      </Button>
      <p className="text-xs text-muted-foreground">{t('packages.envNote')}</p>
    </section>
  )
}
