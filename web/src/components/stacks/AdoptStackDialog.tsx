import { useId, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { DialogDescription, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import {
  ModalFooter,
  ModalHeader,
  ModalShell,
} from '@/components/ui/modal-shell'
import {
  adoptExportQueryOptions,
  type AdoptSelection,
} from '../../queries/iacExport'
import {
  useApplyNewStack,
  useStackPlan,
  type StackApplyInput,
} from '../../queries/stackApply'
import { ApprovalPendingLink, PlanJobStatus } from './PlanJobStatus'

const STACK_NAME = /^[a-z][a-z0-9-]*$/

function Field({
  label,
  value,
  onChange,
}: Readonly<{
  label: string
  value: string
  onChange: (v: string) => void
}>) {
  const id = useId()
  return (
    <div className="min-w-0 space-y-1">
      <Label htmlFor={id} className="text-xs">
        {label}
      </Label>
      <Input
        id={id}
        className="font-mono"
        autoComplete="off"
        spellCheck={false}
        value={value}
        onChange={(e) => {
          onChange(e.target.value)
        }}
      />
    </div>
  )
}

interface Props {
  selection: AdoptSelection
  defaultProject: string
  onClose: () => void
}

function AdoptForm({ selection, defaultProject, onClose }: Readonly<Props>) {
  const { t: ta } = useTranslation('stackApply')
  const exported = useQuery(adoptExportQueryOptions(selection))
  const { plan, preview, job, waiting } = useStackPlan()
  const apply = useApplyNewStack()
  const confirmId = useId()
  const [name, setName] = useState('')
  const [project, setProject] = useState(defaultProject)
  const [confirmed, setConfirmed] = useState(false)

  // An edit makes the shown plan stale, so it has to be previewed again.
  function edited() {
    plan.reset()
    apply.reset()
    setConfirmed(false)
  }

  const files = exported.data?.files ?? []
  // Placeholders mean the caller may not read env values.
  const hidden = files.some((f) => f.content.includes('${{ env.'))
  const input: StackApplyInput = {
    name: name.trim(),
    project: project.trim(),
    files: files.map((f) => ({ name: f.name, content: f.content })),
    secrets: {},
    adopt: true,
  }
  const ready =
    STACK_NAME.test(input.name) &&
    input.project !== '' &&
    files.length > 0 &&
    !hidden
  const hash = preview?.plan?.hash
  const changes =
    preview?.plan?.changes?.filter((c) => c.action !== 'noop') ?? []
  const failed = changes.some((c) => c.action === 'error')
  const needsConfirm = changes.length > 0
  const error = exported.error ?? apply.error ?? plan.error
  const warnings = [
    ...(exported.data?.warnings ?? []),
    ...(preview?.warnings ?? []),
  ]

  return (
    <form
      className="grid gap-4"
      onSubmit={(e) => {
        e.preventDefault()
        if (ready) plan.mutate(input)
      }}
    >
      <ModalHeader>
        <DialogTitle>{ta('adopt.title')}</DialogTitle>
        <DialogDescription>{ta('adopt.description')}</DialogDescription>
      </ModalHeader>
      <div className="grid gap-2 sm:grid-cols-2">
        <Field
          label={ta('name')}
          value={name}
          onChange={(v) => {
            setName(v)
            edited()
          }}
        />
        <Field
          label={ta('project')}
          value={project}
          onChange={(v) => {
            setProject(v)
            edited()
          }}
        />
      </div>
      {exported.isPending ? (
        <p role="status" className="text-xs text-muted-foreground">
          {ta('adopt.reading')}
        </p>
      ) : null}
      {hidden ? (
        <p role="alert" className="text-xs text-destructive">
          {ta('adopt.hidden')}
        </p>
      ) : null}
      {warnings.map((w) => (
        <p key={w} className="text-xs text-muted-foreground">
          {w}
        </p>
      ))}

      {plan.data && !preview ? (
        <div className="text-xs">
          <PlanJobStatus
            stack={input.name}
            job={job.data}
            error={job.error}
            onRetry={() => {
              plan.mutate(input)
            }}
          />
        </div>
      ) : null}
      {preview ? (
        <div className="space-y-2 text-xs">
          {preview.stack_exists ? (
            <p className="text-destructive">{ta('exists')}</p>
          ) : null}
          {changes.length ? (
            <ul className="max-h-48 overflow-y-auto font-mono">
              {changes.map((c) => (
                <li
                  key={`${c.kind}/${c.name}`}
                  className={
                    c.action === 'error' ? 'text-destructive' : undefined
                  }
                >
                  {c.action} {c.kind}/{c.name}
                  {c.reason ? `: ${c.reason}` : ''}
                </li>
              ))}
            </ul>
          ) : (
            <p role="status">{ta('adopt.ownershipOnly')}</p>
          )}
          {failed ? (
            <p role="alert" className="text-destructive">
              {ta('adopt.errors')}
            </p>
          ) : needsConfirm ? (
            <div className="flex items-center gap-2">
              <Checkbox
                id={confirmId}
                checked={confirmed}
                onCheckedChange={(v) => {
                  setConfirmed(v)
                }}
              />
              <Label htmlFor={confirmId} className="text-xs">
                {ta('adopt.confirm')}
              </Label>
            </div>
          ) : null}
        </div>
      ) : null}

      {apply.data ? (
        <p role="status" className="text-sm">
          {apply.data.pending_approval ? ta('pending') : ta('applied')}{' '}
          <Link to="/settings/stacks" className="underline">
            {ta('openStacks')}
          </Link>
        </p>
      ) : null}
      {error ? (
        <p role="alert" className="text-sm text-destructive">
          {error.message}
        </p>
      ) : null}
      <ApprovalPendingLink stack={input.name} error={plan.error} />

      <ModalFooter>
        <Button type="button" variant="outline" onClick={onClose}>
          {apply.data ? ta('done') : ta('cancel')}
        </Button>
        <Button
          type="submit"
          variant="outline"
          disabled={!ready || plan.isPending || waiting || apply.isPending}
        >
          {plan.isPending ? ta('planning') : ta('preview')}
        </Button>
        <Button
          type="button"
          disabled={
            !hash ||
            failed ||
            (needsConfirm && !confirmed) ||
            apply.isPending ||
            Boolean(apply.data)
          }
          onClick={() => {
            if (hash) apply.mutate({ ...input, planHash: hash })
          }}
        >
          {apply.isPending ? ta('applying') : ta('apply')}
        </Button>
      </ModalFooter>
    </form>
  )
}

export function AdoptStackDialog({
  open,
  onClose,
  ...props
}: Readonly<Props & { open: boolean }>) {
  return (
    <ModalShell
      open={open}
      onOpenChange={(next) => {
        if (!next) onClose()
      }}
      size="md"
    >
      {open ? <AdoptForm {...props} onClose={onClose} /> : null}
    </ModalShell>
  )
}

// ref: 72c5062444ab
