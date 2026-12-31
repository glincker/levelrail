import { useTranslation } from 'react-i18next'
import { useEffect, useRef, useState } from 'react'
import { Button } from '@/components/ui/button'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'
import { toast } from '@/components/ui/toast'
import { useApplyPipelineFilters } from '../queries/pipelines'
import type { PipelineFilters } from '../types/pipelines'
import { InfoTip } from './kit'

function toLines(list: string[]): string {
  return list.join('\n')
}

function fromLines(text: string): string[] {
  return text
    .split('\n')
    .map((l) => l.trim())
    .filter((l) => l !== '')
}

// PipelineTriggerFilters edits the path filters on a pipeline's push and
// pull_request triggers, and its report_status flag, by rewriting the YAML
// through the server so the file stays the single source of truth.
export function PipelineTriggerFilters({
  yaml,
  filters,
  onApply,
}: {
  yaml: string
  filters: PipelineFilters
  onApply: (next: string) => void
}) {
  const { t } = useTranslation('pipelines')
  const [paths, setPaths] = useState(toLines(filters.paths))
  const [ignore, setIgnore] = useState(toLines(filters.paths_ignore))
  const [report, setReport] = useState(filters.report_status)
  const apply = useApplyPipelineFilters()
  const latest = useRef(yaml)
  useEffect(() => {
    latest.current = yaml
  }, [yaml])
  const split = filters.split

  const dirty =
    (!split &&
      (paths !== toLines(filters.paths) ||
        ignore !== toLines(filters.paths_ignore))) ||
    report !== filters.report_status

  const submit = () => {
    const snapshot = yaml
    apply.mutate(
      {
        yaml: snapshot,
        ...(split
          ? {}
          : { paths: fromLines(paths), paths_ignore: fromLines(ignore) }),
        report_status: report,
      },
      {
        onSuccess: (next) => {
          if (latest.current !== snapshot) {
            toast.add({
              title: t('triggerFilters.changed'),
              type: 'error',
            })
            return
          }
          onApply(next)
        },
        onError: (e) =>
          toast.add({
            title: t('triggerFilters.applyFailed'),
            description: e.message,
            type: 'error',
          }),
      },
    )
  }

  return (
    <fieldset className="space-y-3 rounded-lg border border-border p-3">
      <legend className="px-1 text-sm font-medium text-foreground">
        {t('triggerFilters.title')}{' '}
      </legend>
      {split ? (
        <p className="text-xs text-muted-foreground">
          {t('triggerFilters.split')}
        </p>
      ) : null}
      <div className="grid gap-4 sm:grid-cols-2">
        <div className="space-y-1.5">
          <Label htmlFor="pipeline-paths" className="flex items-center gap-1.5">
            {t('triggerFilters.onlyFor')}{' '}
            <InfoTip label={t('triggerFilters.aboutPaths')}>
              {t('triggerFilters.pathsHelp')}
            </InfoTip>
          </Label>
          <Textarea
            id="pipeline-paths"
            value={paths}
            onChange={(e) => setPaths(e.target.value)}
            disabled={split}
            rows={3}
            spellCheck={false}
            className="font-mono text-xs"
            placeholder="src/**"
          />
        </div>
        <div className="space-y-1.5">
          <Label
            htmlFor="pipeline-paths-ignore"
            className="flex items-center gap-1.5"
          >
            {t('triggerFilters.skipWhen')}{' '}
            <InfoTip label={t('triggerFilters.aboutIgnore')}>
              {t('triggerFilters.ignoreHelp')}
            </InfoTip>
          </Label>
          <Textarea
            id="pipeline-paths-ignore"
            value={ignore}
            onChange={(e) => setIgnore(e.target.value)}
            disabled={split}
            rows={3}
            spellCheck={false}
            className="font-mono text-xs"
            placeholder="docs/**"
          />
        </div>
      </div>
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex items-center gap-2">
          <Switch
            id="pipeline-report-status"
            checked={report}
            onCheckedChange={setReport}
            aria-label={t('triggerFilters.report')}
          />
          <Label
            htmlFor="pipeline-report-status"
            className="flex items-center gap-1.5"
          >
            {t('triggerFilters.report')}{' '}
            <InfoTip label={t('triggerFilters.aboutReport')}>
              {t('triggerFilters.reportHelp')}
            </InfoTip>
          </Label>
        </div>
        <Button
          size="sm"
          variant="outline"
          onClick={submit}
          disabled={!dirty || apply.isPending}
        >
          {apply.isPending
            ? t('triggerFilters.applying')
            : t('triggerFilters.apply')}
        </Button>
      </div>
    </fieldset>
  )
}
