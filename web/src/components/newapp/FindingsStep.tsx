import { lazy, Suspense, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { CircleCheckGlassIcon, DatabaseGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import {
  Collapsible,
  CollapsiblePanel,
  CollapsibleTrigger,
} from '@/components/ui/collapsible'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import {
  normalizeAnalysis,
  type RawImportAnalysis,
} from '../../queries/importAnalyze'
import { validateEdits, type NewAppEdits } from '../../lib/newApp'
import type { GitSourceBuildType } from '../../types/gitSource'
import type { GitRepoSourceValue } from '../GitRepoSourcePicker'
import { DatabaseFinding, EnvFinding, Finding } from './FindingParts'
import { DetectionSummary } from './DetectionSummary'
import { AppMemoryCards } from '../AppMemoryCards'
import { MonorepoPackages } from './MonorepoPackages'
import { packageBaseDirectory, packageBuildEdits } from '../../lib/packageApps'
import { validateAppName } from '../../lib/repoImport'
import { appNameProblem } from '../../lib/appName'
import { AppNameHint } from '../AppNameHint'
import { useAppListOptional } from '../../queries/apps'

const ImportPlanPreview = lazy(() =>
  import('./ImportPlanPreview').then((m) => ({ default: m.ImportPlanPreview })),
)

const CustomEnvList = lazy(() => import('./CustomEnvList'))
const DatabaseSection = lazy(() =>
  import('./import/DatabaseSection').then((m) => ({
    default: m.DatabaseSection,
  })),
)

const BUILD_TYPES: GitSourceBuildType[] = ['railpack', 'dockerfile', 'static']

/**
 * Step 2, "What we found": every item is a pre-filled, editable suggestion
 * with the evidence that produced it.
 */
export function FindingsStep({
  analysis: rawAnalysis,
  source,
  edits,
  ownName,
  onEdits,
  onReanalyze,
  onBack,
  onNext,
}: {
  analysis: RawImportAnalysis
  source: GitRepoSourceValue
  edits: NewAppEdits
  /** The app an earlier failed deploy already created, so it is not "taken". */
  ownName?: string
  onEdits: (next: NewAppEdits) => void
  onReanalyze: (
    override: {
      base_directory: string
      dockerfile_path: string
      build_type: string
    },
    picked?: Partial<NewAppEdits>,
  ) => void
  onBack: () => void
  onNext: () => void
}) {
  const { t } = useTranslation('newApp')
  const [addingDb, setAddingDb] = useState(false)
  const analysis = useMemo(() => normalizeAnalysis(rawAnalysis), [rawAnalysis])
  const set = <K extends keyof NewAppEdits>(key: K, value: NewAppEdits[K]) => {
    onEdits({ ...edits, [key]: value })
  }
  const problems = validateEdits(edits)
  const apps = useAppListOptional()
  const nameError = validateAppName(
    edits.name,
    new Set((apps.data ?? []).map((a) => a.name).filter((n) => n !== ownName)),
  )
  const required = analysis.env.filter((k) => k.required)
  const optional = analysis.env.filter((k) => !k.required)
  const alternatives = analysis.build.alternatives
  const packages = analysis.packages ?? []

  return (
    <div className="space-y-5">
      {analysis.warnings.map((w) => (
        <Alert key={w.code}>
          <AlertDescription>
            {t(`findings.warnings.${w.code}`, { defaultValue: w.message })}
          </AlertDescription>
        </Alert>
      ))}

      {analysis.detection ? (
        <DetectionSummary
          detection={analysis.detection}
          hideWarnings={analysis.warnings.map((w) => w.code)}
          hideFields={[
            'port',
            'health',
            ...(analysis.start?.value ? ['start'] : []),
          ]}
        />
      ) : null}

      {analysis.monorepo && packages.length > 0 ? (
        <Suspense fallback={null}>
          <ImportPlanPreview source={source} />
        </Suspense>
      ) : null}

      {analysis.monorepo && packages.length > 0 ? (
        <MonorepoPackages
          packages={packages}
          source={source}
          onPick={(pkg) => {
            const nx = packageBuildEdits(pkg)
            onReanalyze(
              {
                base_directory: packageBaseDirectory(pkg),
                dockerfile_path: pkg.dockerfile ?? '',
                build_type: pkg.dockerfile
                  ? 'dockerfile'
                  : (nx.buildType ?? 'railpack'),
              },
              nx,
            )
          }}
        />
      ) : null}

      {analysis.dockerfile_findings?.length ? (
        <section className="space-y-2" aria-labelledby="f-dockerfile">
          <h3 id="f-dockerfile" className="text-sm font-semibold">
            {t('findings.dockerfile.title')}
          </h3>
          <ul className="space-y-2">
            {analysis.dockerfile_findings.map((f) => (
              <li
                key={`${f.rule}:${String(f.line)}`}
                className="flex items-start gap-2 text-sm"
              >
                <Badge variant={f.severity === 'warn' ? 'warning' : 'info'}>
                  {t(`findings.dockerfile.severity.${f.severity}`)}
                </Badge>
                <span>
                  {f.line > 0 ? (
                    <span className="mr-1 text-muted-foreground">
                      {t('findings.dockerfile.line', { line: f.line })}
                    </span>
                  ) : null}
                  {f.message}
                </span>
              </li>
            ))}
          </ul>
        </section>
      ) : null}

      <section className="space-y-3" aria-labelledby="f-app">
        <h3 id="f-app" className="text-sm font-semibold">
          {t('findings.app.title')}
        </h3>
        <div className="grid items-start gap-3 sm:grid-cols-2">
          <Finding
            id="f-name"
            label={t('findings.app.name')}
            evidence={analysis.name.evidence}
          >
            <Input
              id="f-name"
              value={edits.name}
              aria-invalid={nameError !== null}
              aria-describedby={nameError ? 'f-name-error' : undefined}
              onChange={(e) => {
                set('name', e.target.value.toLowerCase())
              }}
            />
            {nameError ? (
              <div id="f-name-error">
                {appNameProblem(edits.name) ? (
                  <AppNameHint
                    value={edits.name}
                    onUse={(next) => {
                      set('name', next)
                    }}
                  />
                ) : (
                  <p role="alert" className="text-xs text-tone-danger">
                    {t(`import.form.nameError.${nameError}`)}
                  </p>
                )}
              </div>
            ) : null}
          </Finding>
          <Finding
            id="f-domain"
            label={t('findings.app.domain')}
            evidence={analysis.domain.evidence}
          >
            <Input
              id="f-domain"
              value={edits.domain}
              placeholder="app.example.com"
              onChange={(e) => {
                set('domain', e.target.value.trim())
              }}
            />
          </Finding>
        </div>
        <div className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
          <Badge variant="info">
            {analysis.stack.framework ?? analysis.stack.runtime}
          </Badge>
          <span>{analysis.stack.evidence}</span>
        </div>
      </section>

      <section className="space-y-3" aria-labelledby="f-build">
        <h3 id="f-build" className="text-sm font-semibold">
          {t('findings.build.title')}
        </h3>
        {alternatives.length > 1 ? (
          <Finding
            id="f-alt"
            label={t('findings.build.app')}
            evidence={t('findings.build.appHint')}
          >
            <Select
              value={`${edits.baseDirectory}|${edits.dockerfilePath}`}
              onValueChange={(v) => {
                const alt = alternatives.find(
                  (a) =>
                    `${a.base_directory ?? ''}|${a.dockerfile_path ?? ''}` ===
                    v,
                )
                if (alt) {
                  onReanalyze({
                    base_directory: alt.base_directory ?? '',
                    dockerfile_path: alt.dockerfile_path ?? '',
                    build_type: alt.build_type,
                  })
                }
              }}
            >
              <SelectTrigger id="f-alt" className="w-full">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {alternatives.map((a) => {
                  const value = `${a.base_directory ?? ''}|${a.dockerfile_path ?? ''}`
                  return (
                    <SelectItem key={value} value={value}>
                      {a.dockerfile_path || a.base_directory || '.'}
                    </SelectItem>
                  )
                })}
              </SelectContent>
            </Select>
          </Finding>
        ) : null}
        <p className="text-xs text-muted-foreground">
          {analysis.build.evidence}
        </p>
        <div className="grid items-start gap-3 sm:grid-cols-2">
          <Finding
            id="f-port"
            label={t('findings.port.label')}
            evidence={analysis.port.evidence}
          >
            <Input
              id="f-port"
              inputMode="numeric"
              value={edits.port > 0 ? String(edits.port) : ''}
              aria-invalid={problems.includes('port')}
              onChange={(e) => {
                set('port', Number.parseInt(e.target.value, 10) || 0)
              }}
            />
          </Finding>
          <Finding
            id="f-health"
            label={t('findings.health.label')}
            evidence={analysis.health.evidence}
          >
            <Input
              id="f-health"
              value={edits.healthPath}
              className="font-mono text-xs"
              onChange={(e) => {
                set('healthPath', e.target.value)
              }}
            />
          </Finding>
        </div>
        <div className="space-y-1.5">
          <p className="text-sm font-medium">{t('import.form.size')}</p>
          <AppMemoryCards
            value={edits.memoryMb}
            detectedMiB={Math.max(
              1,
              Math.round(analysis.memory.bytes / 1_048_576),
            )}
            onChange={(memoryMb) => {
              set('memoryMb', memoryMb)
            }}
          />
        </div>
        {analysis.start?.value ? (
          <Finding
            id="f-start"
            label={t('findings.start.label')}
            evidence={analysis.start.evidence}
          >
            <Input
              id="f-start"
              value={edits.startCommand}
              className="font-mono text-xs"
              onChange={(e) => {
                set('startCommand', e.target.value)
              }}
            />
          </Finding>
        ) : null}
      </section>

      {analysis.databases.length > 0 ? (
        <section className="space-y-3" aria-labelledby="f-db">
          <h3 id="f-db" className="text-sm font-semibold">
            {t('findings.databases.title')}
          </h3>
          {analysis.databases.map((need, i) => {
            const edit = edits.databases[i]
            if (!edit) return null
            return (
              <DatabaseFinding
                key={need.engine}
                need={need}
                edit={edit}
                onChange={(next) => {
                  set(
                    'databases',
                    edits.databases.map((d, j) => (j === i ? next : d)),
                  )
                }}
              />
            )
          })}
        </section>
      ) : null}

      {analysis.databases.length > 0 ? null : addingDb ||
        edits.databases.length > 0 ? (
        <Suspense fallback={null}>
          <DatabaseSection
            analysis={analysis}
            appName={edits.name}
            initial={edits.databases[0]}
            defaultOpen
            onChange={(databases) => {
              // null means nothing chosen yet, which must not drop an earlier pick.
              if (databases) set('databases', databases)
            }}
          />
        </Suspense>
      ) : (
        <Button
          type="button"
          size="sm"
          variant="outline"
          onClick={() => {
            setAddingDb(true)
          }}
        >
          <DatabaseGlassIcon aria-hidden="true" className="size-5" />
          {t('importDatabase.title')}
        </Button>
      )}

      <section className="space-y-3" aria-labelledby="f-env">
        <h3 id="f-env" className="text-sm font-semibold">
          {t('findings.env.title')}
        </h3>
        {analysis.env.length === 0 ? (
          <p className="text-sm text-muted-foreground">
            {t('findings.env.none')}
          </p>
        ) : null}
        {required.map((k) => (
          <EnvFinding
            key={k.key}
            entry={k}
            value={edits.env[k.key] ?? ''}
            onChange={(v) => {
              set('env', { ...edits.env, [k.key]: v })
            }}
          />
        ))}
        {optional.length > 0 ? (
          <Collapsible>
            <CollapsibleTrigger
              render={<Button type="button" variant="outline" size="sm" />}
            >
              {t('findings.env.optional', { count: optional.length })}
            </CollapsibleTrigger>
            <CollapsiblePanel className="space-y-3 pt-3">
              {optional.map((k) => (
                <EnvFinding
                  key={k.key}
                  entry={k}
                  value={edits.env[k.key] ?? ''}
                  onChange={(v) => {
                    set('env', { ...edits.env, [k.key]: v })
                  }}
                />
              ))}
            </CollapsiblePanel>
          </Collapsible>
        ) : null}
        <Suspense fallback={null}>
          <CustomEnvList
            declared={new Set(analysis.env.map((k) => k.key))}
            env={edits.env}
            onChange={(env) => {
              set('env', env)
            }}
          />
        </Suspense>
        <p className="text-xs text-muted-foreground">
          {t('findings.env.noValues')}
        </p>
      </section>

      <Collapsible>
        <CollapsibleTrigger
          render={<Button type="button" variant="outline" size="sm" />}
        >
          {t('findings.advanced.title')}
        </CollapsibleTrigger>
        <CollapsiblePanel className="space-y-3 pt-3">
          <Finding
            id="f-btype"
            label={t('findings.advanced.buildType')}
            evidence=""
          >
            <Select
              value={edits.buildType}
              onValueChange={(v) => {
                set('buildType', v as GitSourceBuildType)
              }}
            >
              <SelectTrigger id="f-btype" className="w-full">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {BUILD_TYPES.map((b) => (
                  <SelectItem key={b} value={b}>
                    {t(`findings.advanced.types.${b}`)}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </Finding>
          {edits.buildType === 'static' ? (
            <div className="flex items-center justify-between gap-3">
              <Label htmlFor="f-spa">{t('findings.advanced.spa')}</Label>
              <Switch
                id="f-spa"
                checked={edits.spa}
                onCheckedChange={(v) => {
                  set('spa', v)
                }}
              />
            </div>
          ) : null}
          <Finding
            id="f-dockerfile"
            label={t('findings.advanced.dockerfile')}
            evidence=""
          >
            <Input
              id="f-dockerfile"
              value={edits.dockerfilePath}
              className="font-mono text-xs"
              onChange={(e) => {
                set('dockerfilePath', e.target.value)
              }}
            />
          </Finding>
          <Finding
            id="f-base"
            label={t('findings.advanced.baseDirectory')}
            evidence=""
          >
            <div className="flex gap-2">
              <Input
                id="f-base"
                value={edits.baseDirectory}
                className="font-mono text-xs"
                onChange={(e) => {
                  set('baseDirectory', e.target.value)
                }}
              />
              <Button
                type="button"
                variant="outline"
                onClick={() => {
                  onReanalyze({
                    base_directory: edits.baseDirectory.trim(),
                    dockerfile_path: edits.dockerfilePath,
                    build_type: edits.buildType,
                  })
                }}
              >
                <CircleCheckGlassIcon
                  className="text-tone-success"
                  size="1.4em"
                  aria-hidden="true"
                />
                {t('findings.advanced.validateDirectory')}
              </Button>
            </div>
          </Finding>
          <Finding
            id="f-mem"
            label={t('findings.advanced.memory')}
            evidence={analysis.memory.evidence}
          >
            <Input
              id="f-mem"
              inputMode="numeric"
              value={String(edits.memoryMb)}
              onChange={(e) => {
                set('memoryMb', Number.parseInt(e.target.value, 10) || 0)
              }}
            />
          </Finding>
        </CollapsiblePanel>
      </Collapsible>

      <div className="flex flex-wrap justify-between gap-2">
        <Button type="button" variant="outline" onClick={onBack}>
          {t('nav.back')}
        </Button>
        <Button
          type="button"
          disabled={problems.length > 0 || nameError !== null}
          onClick={onNext}
        >
          {t('nav.review')}
        </Button>
      </div>
    </div>
  )
}
