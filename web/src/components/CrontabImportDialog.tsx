import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { Textarea } from '@/components/ui/textarea'
import { formatDateTime } from '@/lib/formatDate'
import { jobErrorMessage } from '../lib/jobAccess'
import {
  useCrontabPreview,
  type CrontabPreview,
  type CrontabPreviewJob,
} from '../queries/cronImport'
import { useCreateScheduledTask } from '../queries/scheduledTasks'

interface Outcome {
  created: string[]
  failed?: { line: number; error: string }
}

export function CrontabImportDialog({
  appName,
  onClose,
}: {
  appName: string
  onClose: () => void
}) {
  const { t } = useTranslation(['cronImport', 'jobs'])
  const id = useId()
  const [text, setText] = useState('')
  const [timezone, setTimezone] = useState('')
  const [system, setSystem] = useState(false)
  const [enable, setEnable] = useState(false)
  const [preview, setPreview] = useState<CrontabPreview>()
  const [picked, setPicked] = useState<string[]>([])
  const [outcome, setOutcome] = useState<Outcome>()
  const [creating, setCreating] = useState(false)
  const previewing = useCrontabPreview(appName)
  const create = useCreateScheduledTask(appName)

  // Any edit drops the preview, so only what is on screen can be created.
  function edit(apply: () => void) {
    apply()
    setPreview(undefined)
    setOutcome(undefined)
    previewing.reset()
  }

  function runPreview() {
    setOutcome(undefined)
    previewing.mutate(
      { crontab: text, timezone: timezone.trim(), system },
      {
        onSuccess: (data) => {
          setPreview(data)
          setPicked(data.jobs.filter((j) => !j.exists).map((j) => j.name))
        },
      },
    )
  }

  const created = outcome?.created ?? []
  const pending: CrontabPreviewJob[] =
    preview?.jobs.filter(
      (j) => picked.includes(j.name) && !created.includes(j.name),
    ) ?? []

  // Stops at the first refusal, like the CLI; the rest stay selected.
  async function createPicked() {
    if (!preview) return
    setCreating(true)
    const done = [...created]
    let failed: Outcome['failed']
    for (const job of pending) {
      try {
        await create.mutateAsync({
          name: job.name,
          schedule: job.schedule,
          timezone: preview.timezone,
          command: ['sh', '-c', job.command],
          enabled: enable,
        })
        done.push(job.name)
      } catch (error) {
        failed = {
          line: job.line,
          error: jobErrorMessage(error as Error, t('jobs:accessRule')),
        }
        break
      }
    }
    setOutcome({ created: done, failed })
    setCreating(false)
  }

  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open && !creating) onClose()
      }}
      keepOpenOnOutsidePress
      size="lg"
      title={t('title')}
      subtitle={t('subtitle')}
    >
      <div className="space-y-3">
        <div className="space-y-1">
          <label htmlFor={`${id}-text`} className="text-sm font-medium">
            {t('crontab')}
          </label>
          <Textarea
            id={`${id}-text`}
            rows={6}
            spellCheck={false}
            className="max-h-60 font-mono"
            placeholder="0 3 * * * /usr/local/bin/backup.sh"
            value={text}
            disabled={creating}
            onChange={(e) => edit(() => setText(e.target.value))}
          />
        </div>
        <div className="space-y-1">
          <label htmlFor={`${id}-tz`} className="text-sm font-medium">
            {t('timezone')}
          </label>
          <Input
            id={`${id}-tz`}
            placeholder="UTC"
            value={timezone}
            disabled={creating}
            onChange={(e) => edit(() => setTimezone(e.target.value))}
          />
        </div>
        <label className="flex items-center gap-2 text-sm">
          <Checkbox
            checked={system}
            disabled={creating}
            onCheckedChange={(v) => edit(() => setSystem(v))}
          />
          {t('system')}
        </label>

        {previewing.error ? (
          <p role="alert" className="text-sm text-destructive">
            {jobErrorMessage(previewing.error, t('jobs:accessRule'))}
          </p>
        ) : null}

        {preview ? (
          <div className="space-y-3">
            <h3 className="text-sm font-medium">
              {t('jobsHeading', { zone: preview.timezone })}
            </h3>
            {preview.jobs.length === 0 ? (
              <p className="text-sm text-muted-foreground">{t('none')}</p>
            ) : (
              <ul className="divide-y divide-border rounded-lg border border-border">
                {preview.jobs.map((job) => (
                  <li key={job.name} className="p-2">
                    <label className="flex items-start gap-2">
                      <Checkbox
                        aria-label={t('select', { line: job.line })}
                        checked={picked.includes(job.name)}
                        disabled={
                          creating || job.exists || created.includes(job.name)
                        }
                        onCheckedChange={(v) =>
                          setPicked((prev) =>
                            v
                              ? [...prev, job.name]
                              : prev.filter((n) => n !== job.name),
                          )
                        }
                      />
                      <span className="min-w-0 flex-1 space-y-0.5">
                        <span className="flex flex-wrap items-center gap-1.5 text-sm font-medium">
                          {job.name}
                          {job.exists ? (
                            <Badge variant="muted">{t('exists')}</Badge>
                          ) : null}
                          {created.includes(job.name) ? (
                            <Badge variant="outline">{t('created')}</Badge>
                          ) : null}
                          {job.check_path ? (
                            <Badge variant="outline">{t('checkPath')}</Badge>
                          ) : null}
                        </span>
                        {job.user ? (
                          <span className="block text-xs text-warning">
                            {t('ranAs', { user: job.user })}
                          </span>
                        ) : null}
                        <span className="block font-mono text-xs break-all">
                          {job.command}
                        </span>
                        <span className="block text-xs text-muted-foreground">
                          <span className="font-mono">{job.schedule}</span>{' '}
                          {t('nextRun', {
                            time: formatDateTime(new Date(job.next_run)),
                          })}
                        </span>
                      </span>
                    </label>
                  </li>
                ))}
              </ul>
            )}
            {preview.jobs.length > 0 ? (
              <p className="text-xs text-muted-foreground">{t('shellNote')}</p>
            ) : null}
            {preview.skipped.length > 0 ? (
              <div>
                <h3 className="text-sm font-medium">{t('skippedHeading')}</h3>
                <ul className="text-xs text-muted-foreground">
                  {preview.skipped.map((s) => (
                    <li key={s.line}>
                      {t('skippedLine', {
                        line: s.line,
                        reason: t(`skip.${s.code}`, { ref: s.ref_line }),
                      })}
                    </li>
                  ))}
                </ul>
              </div>
            ) : null}
            {preview.env_names.length > 0 ? (
              <p className="text-xs text-muted-foreground">
                {t('envNames', { names: preview.env_names.join(', ') })}
              </p>
            ) : null}
            <label className="flex items-center gap-2 text-sm">
              <Checkbox
                checked={enable}
                disabled={creating}
                onCheckedChange={setEnable}
              />
              {t('enable')}
            </label>
          </div>
        ) : null}

        {outcome ? (
          <div role="status" className="text-sm">
            <p>{t('createdCount', { n: outcome.created.length })}</p>
            {outcome.failed ? (
              <p className="text-destructive">{t('failed', outcome.failed)}</p>
            ) : null}
          </div>
        ) : null}
      </div>
      <ModalFooter>
        <Button
          type="button"
          variant="ghost"
          onClick={onClose}
          disabled={creating}
        >
          {t('close')}
        </Button>
        {preview ? (
          <Button
            type="button"
            disabled={creating || pending.length === 0}
            onClick={() => void createPicked()}
          >
            {t('create', { n: pending.length })}
          </Button>
        ) : (
          <Button
            type="button"
            disabled={!text.trim() || previewing.isPending}
            onClick={runPreview}
          >
            {t('preview')}
          </Button>
        )}
      </ModalFooter>
    </ModalShell>
  )
}

// ref: d8fd72532f26
