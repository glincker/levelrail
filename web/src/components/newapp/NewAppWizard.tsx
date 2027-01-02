import { useCallback, useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import type { TFunction } from 'i18next'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { Skeleton } from '@/components/ui/skeleton'
import { toast } from '@/components/ui/toast'
import { cn } from '@/lib/utils'
import {
  analyzeImport,
  type ImportAnalysis,
  type ImportAnalyzeRequest,
} from '../../queries/importAnalyze'
import { appKeys } from '../../queries/apps'
import {
  ApplyStepError,
  applyNewApp,
  editsFromAnalysis,
  type ApplyStep,
  type NewAppEdits,
} from '../../lib/newApp'
import {
  clearImportDraft,
  loadImportDraft,
  saveImportDraft,
} from '../../lib/importDraft'
import type { GitRepoSourceValue } from '../GitRepoSourcePicker'
import { failedOutcomes, type OptionOutcome } from '../../lib/deployOptions'
import { clearDraftsByPrefix } from '../../hooks/useDraft'
import { useIsDemo } from '../../hooks/useDemo'
import { DemoSampleAppResult } from '../demo/DemoSampleResults'
import type { NewAppView, SetNewAppView } from '../../lib/newAppView'
import { SourceStep } from './SourceStep'
import { CopyViewLink } from './CopyViewLink'
import { FindingsStep } from './FindingsStep'
import { ReviewStep } from './ReviewStep'
import { useReleaseNewAppGuard } from '../../hooks/useNewAppGuard'

type StepId = 'source' | 'findings' | 'review'
const STEPS: StepId[] = ['source', 'findings', 'review']

function failureText(t: TFunction<'newApp'>, o: OptionOutcome): string {
  const reason =
    o.reason === 'path'
      ? t('deployOptions.jobs.pathError')
      : o.reason === 'cron'
        ? t('deployOptions.jobs.cronError')
        : o.reason
  if (o.key === 'previews')
    return t('deployOptions.failed.previews', { reason })
  if (o.key === 'job')
    return t('deployOptions.failed.job', { reason, path: o.subject })
  return t('deployOptions.failed.deployOnPush', { reason })
}

interface Failure {
  step: ApplyStep
  message: string
  appCreated: boolean
  code?: string
}

export interface WizardInitial {
  source: GitRepoSourceValue
  name?: string
  port?: number
  /** Env var names from a link, shown as empty inputs to fill in. */
  env?: string[]
}

/**
 * The suggestion-driven "New app" flow: where it is from, what we found,
 * review and deploy. The analysis is read-only; nothing exists until the
 * final Deploy.
 */
export function NewAppWizard({
  initial,
  connectSlot,
  view,
  onView,
  nodeId,
  placementPending = false,
  onCreated,
}: {
  initial?: WizardInitial
  connectSlot?: HTMLElement | null
  /** URL-held state for deep links; without it the wizard keeps its own. */
  view?: NewAppView
  onView?: SetNewAppView
  /** Server picked before the wizard opened, e.g. from the Add server finish step. */
  nodeId?: string
  /** The linked server is still resolving; deploying now would place automatically. */
  placementPending?: boolean
  /** Embeds the git part alone in another flow, which takes over once the app exists. */
  onCreated?: (appName: string) => void
} = {}) {
  const { t } = useTranslation('newApp')
  const navigate = useNavigate()
  const releaseGuard = useReleaseNewAppGuard()
  const queryClient = useQueryClient()
  // A link-provided source starts fresh; a stale draft must not win over it.
  const [draft] = useState(() => (initial ? null : loadImportDraft()))
  const linkEdits = useRef(
    initial ? { name: initial.name, port: initial.port } : null,
  )
  const [localStep, setLocalStep] = useState<StepId>('source')
  const [source, setSource] = useState<GitRepoSourceValue | null>(
    draft && draft.step !== 'source' ? draft.source : (initial?.source ?? null),
  )
  const [analysis, setAnalysis] = useState<ImportAnalysis | null>(null)
  const [edits, setEdits] = useState<NewAppEdits | null>(null)
  const [failure, setFailure] = useState<Failure | null>(null)
  const isDemo = useIsDemo()
  // Outlives Back and re-analyze, so a retry never recreates the same app.
  const createdApp = useRef<string | null>(null)
  const [ownName, setOwnName] = useState<string>()
  const [sampleDone, setSampleDone] = useState(false)
  const resumeStep = useRef<StepId | null>(draft?.step ?? null)
  // A linked later step only shows once its analysis exists; until then step 1 does.
  const wanted = onView && view ? view.step : localStep
  const step: StepId =
    wanted === 'source' || (analysis && edits) ? wanted : 'source'
  const setStep = useCallback(
    (s: StepId) => {
      if (onView) onView({ step: s })
      else setLocalStep(s)
    },
    [onView],
  )

  const analyze = useMutation({
    meta: { errorToast: false },
    mutationFn: (req: ImportAnalyzeRequest) => analyzeImport(req),
  })

  const deploy = useMutation({
    mutationFn: (job: DeployJob) =>
      applyNewApp(
        job.analysis,
        job.source,
        nodeId ? { ...job.edits, nodeId } : job.edits,
        job.resume,
      ),
    onSuccess: (result) => {
      clearImportDraft()
      clearDraftsByPrefix('repo-')
      void queryClient.invalidateQueries({ queryKey: appKeys.list() })
      const failed = failedOutcomes(result.options)
      if (!onCreated || failed.length > 0) {
        toast.add({
          title: t('toast.created', { name: result.appName }),
          description:
            failed.length > 0
              ? failed.map((o) => failureText(t, o)).join(' ')
              : t('toast.watching'),
          type: failed.length > 0 ? 'warning' : 'success',
        })
      }
      if (onCreated) {
        onCreated(result.appName)
        return
      }
      releaseGuard()
      void navigate({
        to: '/apps/$name/deploys/$deployId/logs',
        params: { name: result.appName, deployId: result.deployId },
      })
    },
    onError: (err, job) => {
      if (err instanceof ApplyStepError) {
        if (err.appCreated) {
          createdApp.current = job.edits.name
          setOwnName(job.edits.name)
        }
        setFailure({
          step: err.step,
          message: err.message,
          appCreated: err.appCreated,
          code: err.code,
        })
      } else {
        setFailure({
          step: 'app',
          message: err instanceof Error ? err.message : String(err),
          appCreated: false,
        })
      }
    },
  })

  function run(
    src: GitRepoSourceValue,
    override: Partial<ImportAnalyzeRequest> = {},
    keepEnv: Record<string, string> = {},
    picked: Partial<NewAppEdits> = {},
  ) {
    setSource(src)
    runAnalysis(src, override, keepEnv, picked)
  }

  function runAnalysis(
    src: GitRepoSourceValue,
    override: Partial<ImportAnalyzeRequest>,
    keepEnv: Record<string, string>,
    picked: Partial<NewAppEdits> = {},
  ) {
    analyze.mutate(
      {
        repo_url: src.repoUrl,
        ref: src.branch || undefined,
        token: src.token,
        ...override,
      },
      {
        onSuccess: (result) => {
          setAnalysis(result)
          const fromLink = linkEdits.current
          linkEdits.current = null
          setEdits({
            ...editsFromAnalysis(result),
            ...picked,
            env: keepEnv,
            ...(fromLink?.name ? { name: fromLink.name } : {}),
            ...(fromLink?.port ? { port: fromLink.port } : {}),
          })
          setStep(resumeStep.current ?? 'findings')
          resumeStep.current = null
        },
      },
    )
  }

  useEffect(() => {
    if (!initial) return
    runAnalysis(
      initial.source,
      {},
      Object.fromEntries((initial.env ?? []).map((k) => [k, ''])),
    )
    // start once on mount, the user already pressed the button on /deploy
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])

  useEffect(() => {
    if (!draft || draft.step === 'source') return
    runAnalysis(
      draft.source,
      draft.baseDirectory ? { base_directory: draft.baseDirectory } : {},
      {},
    )
    // restore once on mount
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])

  useEffect(() => {
    if (!source || step === 'source') return
    const safe = {
      provider: source.provider,
      repoUrl: source.repoUrl,
      branch: source.branch,
      providerRef: source.providerRef,
    }
    saveImportDraft({
      step,
      source: safe,
      baseDirectory: edits?.baseDirectory ?? '',
    })
  }, [source, step, edits?.baseDirectory])

  useEffect(() => {
    if (!onView || wanted === step) return
    if (analyze.isPending || resumeStep.current !== null) return
    onView({ step }, { replace: true })
  }, [onView, wanted, step, analyze.isPending])

  const setProject = useCallback((projectId: string) => {
    setEdits((prev) => (prev ? { ...prev, projectId } : prev))
  }, [])

  const current = STEPS.indexOf(step)
  const last = STEPS.length - 1

  return (
    <div className="w-full max-w-4xl space-y-5">
      <div className={cn('flex items-center gap-3', onCreated && 'hidden')}>
        <ol
          className="flex min-w-0 flex-1 items-center gap-2"
          aria-label={t('steps.label')}
        >
          {STEPS.map((s, i) => (
            <li
              key={s}
              aria-current={i === current ? 'step' : undefined}
              className={cn('flex items-center gap-2', i < last && 'flex-1')}
            >
              <span
                className={cn(
                  'flex size-7 shrink-0 items-center justify-center rounded-full text-xs font-semibold tabular-nums',
                  i === current
                    ? 'bg-tone-accent-solid text-background shadow-sm'
                    : i < current
                      ? 'bg-tone-accent-soft text-tone-accent'
                      : 'text-muted-foreground ring-1 ring-border ring-inset',
                )}
              >
                {i + 1}
              </span>
              <span
                className={cn(
                  'text-sm whitespace-nowrap',
                  i === current
                    ? 'font-semibold text-foreground'
                    : 'hidden text-muted-foreground sm:inline',
                )}
              >
                {t(`steps.${s}`)}
              </span>
              {i < last ? (
                <span
                  aria-hidden="true"
                  className={cn(
                    'h-px min-w-3 flex-1',
                    i < current ? 'bg-tone-accent-solid/50' : 'bg-border',
                  )}
                />
              ) : null}
            </li>
          ))}
        </ol>
        {onView ? <CopyViewLink /> : null}
      </div>

      {step === 'source' ? (
        <>
          {analyze.isPending ? (
            <AnalyzingSkeleton label={t('source.analyzing')} />
          ) : null}
          <div className={analyze.isPending ? 'hidden' : undefined}>
            <SourceStep
              gitOnly={onCreated !== undefined}
              nodeId={nodeId}
              connectSlot={connectSlot}
              busy={analyze.isPending}
              error={analyze.isError ? analyze.error.message : null}
              deploying={deploy.isPending}
              failure={failure?.message ?? null}
              view={view}
              onView={onView}
              onSource={(src) => {
                run(src)
              }}
              onImport={(src, a, e) => {
                setFailure(null)
                setSource(src)
                setAnalysis(a)
                setEdits(e)
                deploy.mutate({
                  analysis: a,
                  source: src,
                  edits: e,
                  resume: createdApp.current === e.name,
                })
              }}
            />
          </div>
        </>
      ) : null}

      {step === 'findings' && analysis && edits && source ? (
        analyze.isPending ? (
          <AnalyzingSkeleton label={t('source.analyzing')} />
        ) : (
          <FindingsStep
            ownName={ownName}
            analysis={analysis}
            source={source}
            edits={edits}
            onEdits={setEdits}
            onReanalyze={(override, picked) => {
              run(source, override, edits.env, picked)
            }}
            onBack={() => {
              clearImportDraft()
              setStep('source')
            }}
            onNext={() => {
              setFailure(null)
              setStep('review')
            }}
          />
        )
      ) : null}

      {step === 'review' && analysis && edits && sampleDone ? (
        <DemoSampleAppResult
          name={edits.name}
          onBack={() => {
            setSampleDone(false)
          }}
        />
      ) : null}

      {step === 'review' && analysis && edits && !sampleDone ? (
        <ReviewStep
          onProject={setProject}
          analysis={analysis}
          edits={edits}
          deploying={deploy.isPending}
          blocked={placementPending}
          failure={failure}
          onBack={() => {
            setStep('findings')
          }}
          onDeploy={() => {
            setFailure(null)
            // The server refuses writes in demo, so show a sample result instead.
            if (isDemo) {
              setSampleDone(true)
              return
            }
            if (analysis && source && edits) {
              deploy.mutate({
                analysis,
                source,
                edits,
                resume: createdApp.current === edits.name,
              })
            }
          }}
        />
      ) : null}
    </div>
  )
}

interface DeployJob {
  analysis: ImportAnalysis
  source: GitRepoSourceValue
  edits: NewAppEdits
  resume: boolean
}

function AnalyzingSkeleton({ label }: { label: string }) {
  return (
    <div className="space-y-3" role="status" aria-live="polite">
      <p className="text-sm text-muted-foreground">{label}</p>
      <Skeleton className="h-10 w-full" />
      <Skeleton className="h-10 w-full" />
      <Skeleton className="h-24 w-full" />
    </div>
  )
}
