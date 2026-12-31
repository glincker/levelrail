import { lazy, Suspense, useEffect, useRef, useState } from 'react'
import { flushSync } from 'react-dom'
import { Link, useNavigate } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  CircleAlertGlassIcon,
  CircleCheckGlassIcon,
  SaveGlassIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { EmptyState } from '@/components/ui/empty-state'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Skeleton } from '@/components/ui/skeleton'
import { toast } from '@/components/ui/toast'
import { cn } from '@/lib/utils'
import { useDebouncedValue } from '../hooks/useDebouncedValue'
import { useUnsavedGuard } from '../hooks/useUnsavedGuard'
import {
  usePipeline,
  useSavePipeline,
  useValidatePipeline,
} from '../queries/pipelines'
import { jobLine } from '../lib/pipelineDesign'
import { lineOffsets, NEW_PIPELINE_YAML } from '../lib/pipelineTemplate'
import { PipelineTriggerFilters } from './PipelineTriggerFilters'
import type { PipelineIssue } from '../types/pipelines'

const LINE_HEIGHT_CLASS = 'leading-5'

const PipelineDesigner = lazy(
  () => import('./pipelineDesigner/PipelineDesigner'),
)

function IssueList({
  issues,
  onJump,
}: {
  issues: PipelineIssue[]
  onJump: (line: number) => void
}) {
  const { t } = useTranslation('pipelines')
  return (
    <ul className="space-y-1 text-sm" aria-label={t('editor.problems')}>
      {issues.map((i, n) => (
        <li key={n}>
          <button
            type="button"
            onClick={() => onJump(i.line)}
            className="flex w-full items-start gap-2 rounded-md px-2 py-1 text-left text-destructive hover:bg-destructive/10"
          >
            <CircleAlertGlassIcon
              className="mt-0.5 size-5 shrink-0 text-tone-danger"
              aria-hidden="true"
            />
            <span>
              {i.line > 0 ? (
                <span className="font-mono">
                  {t('editor.line', { line: i.line })}{' '}
                </span>
              ) : null}
              {i.message}
            </span>
          </button>
        </li>
      ))}
    </ul>
  )
}

function YamlBox({
  value,
  onChange,
  errorLines,
  boxRef,
}: {
  value: string
  onChange: (next: string) => void
  errorLines: Set<number>
  boxRef: React.RefObject<HTMLTextAreaElement | null>
}) {
  const { t } = useTranslation('pipelines')
  const gutterRef = useRef<HTMLDivElement>(null)
  const count = value.split('\n').length
  return (
    <div className="flex h-[28rem] overflow-hidden rounded-lg border border-input font-mono text-xs">
      <div
        ref={gutterRef}
        aria-hidden="true"
        className={cn(
          'w-10 shrink-0 select-none overflow-hidden bg-muted py-2 pr-2 text-right text-muted-foreground',
          LINE_HEIGHT_CLASS,
        )}
      >
        {Array.from({ length: count }, (_, i) => (
          <div
            key={i}
            className={
              errorLines.has(i + 1) ? 'font-bold text-destructive' : ''
            }
          >
            {i + 1}
          </div>
        ))}
      </div>
      <textarea
        ref={boxRef}
        value={value}
        onChange={(e) => onChange(e.target.value)}
        onScroll={(e) => {
          if (gutterRef.current) {
            gutterRef.current.scrollTop = e.currentTarget.scrollTop
          }
        }}
        spellCheck={false}
        wrap="off"
        aria-label={t('editor.yaml')}
        className={cn(
          'min-w-0 flex-1 resize-none overflow-auto bg-transparent px-2 py-2 outline-none focus-visible:ring-2 focus-visible:ring-ring/50',
          LINE_HEIGHT_CLASS,
        )}
      />
    </div>
  )
}

export function PipelineEditor({
  appName,
  pipelineName,
}: {
  appName: string
  pipelineName?: string
}) {
  const existing = usePipeline(appName, pipelineName ?? '')
  const isEdit = Boolean(pipelineName)
  const [name, setName] = useState('')
  const [yaml, setYaml] = useState<string | null>(
    isEdit ? null : NEW_PIPELINE_YAML,
  )
  const boxRef = useRef<HTMLTextAreaElement>(null)
  const save = useSavePipeline(appName)
  const { t } = useTranslation('pipelines')
  const validate = useValidatePipeline(appName)
  const navigate = useNavigate()

  const text = yaml ?? existing.data?.yaml ?? ''
  const debounced = useDebouncedValue(text, 400)
  const { mutate: runValidate } = validate
  useEffect(() => {
    if (debounced.trim() !== '') {
      runValidate(debounced)
    }
  }, [debounced, runValidate])

  const [saved, setSaved] = useState<string | null>(null)
  const baseline =
    saved ?? (isEdit ? existing.data?.yaml : NEW_PIPELINE_YAML) ?? ''
  const guard = useUnsavedGuard(yaml !== null && yaml !== baseline)

  if (isEdit && existing.isLoading) {
    return <Skeleton className="h-96 w-full" />
  }
  if (isEdit && existing.error) {
    return (
      <EmptyState
        icon={<CircleAlertGlassIcon className="size-6 text-tone-danger" />}
        title={t('editor.loadFailed')}
        description={existing.error.message}
        action={
          <Button
            variant="outline"
            size="sm"
            onClick={() => {
              void existing.refetch()
            }}
          >
            {t('editor.retry')}
          </Button>
        }
      />
    )
  }

  const issues = validate.data?.issues ?? []
  const settled = debounced === text && validate.isSuccess
  const valid = settled && validate.data?.valid === true
  const errorLines = new Set(issues.map((i) => i.line).filter((l) => l > 0))

  const jump = (line: number, focus = true) => {
    const box = boxRef.current
    if (!box || line < 1) {
      return
    }
    const [start, end] = lineOffsets(text, line)
    if (focus) {
      box.focus()
    }
    box.setSelectionRange(start, end)
    box.scrollTop = Math.max(0, (line - 3) * 20)
  }

  const submit = () =>
    save.mutate(
      {
        existing: pipelineName,
        req: { name: pipelineName ? undefined : name || undefined, yaml: text },
      },
      {
        onSuccess: () => {
          // Commit before navigating so the guard does not block its own save.
          flushSync(() => setSaved(text))
          toast.add({ title: t('editor.saved'), type: 'success' })
          void navigate({
            to: '/apps/$name/pipelines',
            params: { name: appName },
          })
        },
        onError: (e) => toast.add({ title: e.message, type: 'error' }),
      },
    )

  return (
    <section className="space-y-4 rounded-lg border border-border p-4">
      <div className="flex flex-wrap items-end justify-between gap-3">
        <div>
          <h2 className="text-sm font-semibold text-foreground">
            {isEdit
              ? t('editor.editTitle', { name: pipelineName })
              : t('editor.newTitle')}
          </h2>
          <p className="mt-1 text-xs text-muted-foreground">
            <Link
              to="/apps/$name/pipelines"
              params={{ name: appName }}
              className="underline underline-offset-2"
            >
              {t('editor.back')}
            </Link>
            {isEdit && pipelineName ? (
              <Link
                to="/apps/$name/pipelines/$pipeline/tests"
                params={{ name: appName, pipeline: pipelineName }}
                className="ml-3 underline underline-offset-2"
              >
                {t('testHistory.open')}
              </Link>
            ) : null}
          </p>
        </div>
        {!isEdit ? (
          <div className="space-y-1.5">
            <Label htmlFor="pipeline-name">{t('editor.nameLabel')}</Label>
            <Input
              id="pipeline-name"
              value={name}
              onChange={(e) => setName(e.target.value)}
              className="w-56"
            />
          </div>
        ) : null}
      </div>
      <div className="grid items-start gap-3 xl:grid-cols-2">
        <YamlBox
          value={text}
          onChange={setYaml}
          errorLines={errorLines}
          boxRef={boxRef}
        />
        <Suspense fallback={<Skeleton className="h-64 w-full" />}>
          <PipelineDesigner
            yaml={debounced}
            source={text}
            onChange={setYaml}
            onShowYaml={() => boxRef.current?.focus()}
            onSelectJob={(key) => jump(jobLine(text, key), false)}
          />
        </Suspense>
      </div>
      {valid && validate.data?.filters ? (
        <PipelineTriggerFilters
          key={JSON.stringify(validate.data.filters)}
          yaml={text}
          filters={validate.data.filters}
          onApply={setYaml}
        />
      ) : null}
      <div aria-live="polite" className="text-sm">
        {valid ? (
          <>
            <p className="flex items-center gap-1.5 text-green-700 dark:text-green-400">
              <CircleCheckGlassIcon
                className="size-5 text-tone-success"
                aria-hidden="true"
              />
              {t('editor.valid')}{' '}
              {validate.data?.jobs
                ? t('editor.jobs', { jobs: validate.data.jobs })
                : ''}
            </p>
            {issues.length > 0 ? (
              <IssueList issues={issues} onJump={(line) => jump(line)} />
            ) : null}
          </>
        ) : issues.length > 0 ? (
          <IssueList issues={issues} onJump={(line) => jump(line)} />
        ) : (
          <p className="text-muted-foreground">{t('editor.checking')}</p>
        )}
      </div>
      <Button onClick={submit} disabled={!valid || save.isPending}>
        <SaveGlassIcon size="1.4em" aria-hidden="true" />
        {save.isPending ? t('editor.saving') : t('editor.save')}
      </Button>
      {guard}
    </section>
  )
}
