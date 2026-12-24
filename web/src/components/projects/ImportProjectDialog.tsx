import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { Banner } from '@/components/ui/banner'
import { Button } from '@/components/ui/button'
import { CommandBlock } from '@/components/ui/code-block'
import { Field, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { SecretInput } from '@/components/ui/secret-input'
import { activeClient } from '../../lib/cliCommand'
import { IacIssuesError } from '../../queries/iac'
import {
  NotAnArchiveError,
  useImportProject,
  usePlanProjectImport,
  type ProjectImportPlan,
  type ProjectImportResponse,
} from '../../queries/projectImport'
import { useProjectListOptional } from '../../queries/projects'
import { ImportPlanView, ImportSteps } from './ImportPlanView'
import { archiveText } from './archiveText'

export default function ImportProjectDialog({
  onClose,
}: {
  onClose: () => void
}) {
  const t = useUntypedNamespaceT('projectImport')
  const [file, setFile] = useState<File | null>(null)
  const [rename, setRename] = useState('')
  const [passphrase, setPassphrase] = useState('')
  const [plan, setPlan] = useState<ProjectImportPlan | null>(null)
  // Any edit after a review makes the plan stale, so only a reviewed plan is ever imported.
  const [stale, setStale] = useState(false)
  const [done, setDone] = useState<ProjectImportResponse | null>(null)
  const review = usePlanProjectImport()
  const create = useImportProject()
  const busy = review.isPending || create.isPending
  const args = { file: file as File, rename, passphrase }

  const runReview = (picked: File) => {
    create.reset()
    review.mutate(
      { ...args, file: picked },
      {
        onSuccess: (r) => {
          setPlan(r.plan)
          setStale(false)
        },
      },
    )
  }

  const pick = (picked: File | undefined) => {
    if (!picked) return
    setFile(picked)
    setPlan(null)
    runReview(picked)
  }

  const runImport = () => {
    review.reset()
    create.mutate(
      { ...args, expectedPlanHash: plan?.hash },
      {
        onSuccess: (r) => {
          setPlan(r.plan)
          if (r.result) {
            setPassphrase('')
            setDone(r)
          }
        },
        onError: () => setStale(true),
      },
    )
  }

  const error = review.error ?? create.error
  const ready = plan !== null && !stale
  const blocked = ready && plan.conflicts.length > 0
  const status = review.isPending
    ? t('reviewing')
    : create.isPending
      ? t('importing')
      : null

  return (
    <ModalShell
      open
      onOpenChange={(next) => {
        // Closing mid import would hide the result of a change already under way.
        if (!next && !create.isPending) onClose()
      }}
      size="md"
      title={t('title')}
      subtitle={t('description')}
      keepOpenOnOutsidePress
      focusBody
    >
      {done?.result ? (
        <ImportDone response={done} onClose={onClose} />
      ) : (
        <form
          className="space-y-4"
          onSubmit={(e) => {
            e.preventDefault()
            if (!file || busy) return
            if (!ready) runReview(file)
            else if (!blocked) runImport()
          }}
        >
          <Field>
            <FieldLabel htmlFor="project-import-file">{t('file')}</FieldLabel>
            <Input
              id="project-import-file"
              type="file"
              accept=".lrx"
              disabled={busy}
              onChange={(e) => pick(e.target.files?.[0])}
            />
          </Field>
          {plan ? (
            <div className="grid gap-3 sm:grid-cols-2">
              <Field>
                <FieldLabel htmlFor="project-import-name">
                  {t('name')}
                </FieldLabel>
                <Input
                  id="project-import-name"
                  autoComplete="off"
                  disabled={busy}
                  placeholder={archiveText(plan.source_project)}
                  value={rename}
                  onChange={(e) => {
                    setRename(e.target.value)
                    setStale(true)
                  }}
                />
              </Field>
              {plan.secrets_included ? (
                <Field>
                  <FieldLabel htmlFor="project-import-passphrase">
                    {t('passphrase')}
                  </FieldLabel>
                  <SecretInput
                    id="project-import-passphrase"
                    autoComplete="off"
                    disabled={busy}
                    value={passphrase}
                    onChange={(e) => {
                      setPassphrase(e.target.value)
                      setStale(true)
                    }}
                  />
                </Field>
              ) : null}
            </div>
          ) : (
            <div className="space-y-1">
              <p className="text-xs text-muted-foreground">{t('cliHint')}</p>
              <CommandBlock
                code={`${activeClient()} projects export NAME --out NAME.lrx`}
                wrap
              />
            </div>
          )}
          {error ? <ImportError error={error} /> : null}
          {ready ? <ImportPlanView plan={plan} /> : null}
          <ModalFooter
            status={
              <span role="status" className="text-xs text-muted-foreground">
                {status ?? (plan && stale ? t('changed') : null)}
              </span>
            }
          >
            <Button
              type="button"
              variant="outline"
              disabled={create.isPending}
              onClick={onClose}
            >
              {t('cancel')}
            </Button>
            <Button type="submit" disabled={!file || busy || blocked}>
              {ready ? t('import') : t('review')}
            </Button>
          </ModalFooter>
        </form>
      )}
    </ModalShell>
  )
}

function ImportError({ error }: { error: Error }) {
  const t = useUntypedNamespaceT('projectImport')
  if (error instanceof NotAnArchiveError) {
    return <Banner variant="critical" title={t('notArchive')} />
  }
  return (
    <Banner variant="critical" title={t('failed')}>
      <p className="break-words">{archiveText(error.message)}</p>
      {error instanceof IacIssuesError ? (
        <ul className="mt-1 max-h-40 space-y-1 overflow-y-auto break-words">
          {error.issues.map((issue, i) => (
            <li key={`${String(i)}-${issue.message}`}>
              {archiveText(
                `${issue.file ?? ''}:${String(issue.line)} ${issue.message}`,
              )}
            </li>
          ))}
        </ul>
      ) : null}
    </Banner>
  )
}

function ImportDone({
  response: { plan, result },
  onClose,
}: {
  response: ProjectImportResponse
  onClose: () => void
}) {
  const t = useUntypedNamespaceT('projectImport')
  const { data: projects } = useProjectListOptional()
  const project = projects?.find((p) => p.name === plan.project)
  const problems = (result?.results ?? []).filter(
    (r) => r.status !== 'applied' && r.status !== 'noop',
  )
  return (
    <div className="space-y-4">
      <div role="status">
        <Banner
          variant={problems.length > 0 ? 'warning' : 'success'}
          title={t(problems.length > 0 ? 'done.partial' : 'done.title', {
            project: archiveText(plan.project),
          })}
        >
          {t('done.counts', {
            applied: result?.applied ?? 0,
            problems: problems.length,
          })}
        </Banner>
      </div>
      {problems.length > 0 ? (
        <ul className="max-h-56 space-y-1 overflow-y-auto text-sm break-words">
          {problems.map((r, i) => (
            <li key={`${String(i)}-${r.name}`}>
              {archiveText(
                `${r.kind} ${r.name}: ${r.error ?? r.reason ?? r.status}`,
              )}
            </li>
          ))}
        </ul>
      ) : null}
      <ImportSteps steps={plan.manual_steps} />
      <ModalFooter>
        <Button variant="outline" onClick={onClose}>
          {t('close')}
        </Button>
        {project ? (
          <Button
            render={<Link to="/projects/$id" params={{ id: project.id }} />}
          >
            {t('done.open')}
          </Button>
        ) : null}
      </ModalFooter>
    </div>
  )
}

// ref: fc740c40008c
