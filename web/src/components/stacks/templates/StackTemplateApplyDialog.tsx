import { useId, useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { DialogDescription, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import {
  ModalFooter,
  ModalHeader,
  ModalShell,
} from '@/components/ui/modal-shell'
import {
  useApplyNewStack,
  useStackPlan,
  type StackApplyInput,
} from '../../../queries/stackApply'
import { ApprovalPendingLink, PlanJobStatus } from '../PlanJobStatus'
import type { StackTemplateFile } from '../../../types/stackTemplates'

function LabeledInput({
  label,
  value,
  onChange,
  type,
}: Readonly<{
  label: string
  value: string
  onChange: (v: string) => void
  type?: string
}>) {
  const id = useId()
  return (
    <div className="min-w-0 space-y-1">
      <Label htmlFor={id} className="text-xs">
        {label}
      </Label>
      <Input
        id={id}
        type={type}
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

interface ApplyProps {
  defaultName: string
  files: readonly StackTemplateFile[]
  secretNames: readonly string[]
}

function ApplyForm({
  defaultName,
  files,
  secretNames,
  onClose,
}: Readonly<ApplyProps & { onClose: () => void }>) {
  const { t } = useTranslation('stackApply')
  const { plan, preview, job, waiting } = useStackPlan()
  const apply = useApplyNewStack()
  const [name, setName] = useState(defaultName)
  const [project, setProject] = useState(defaultName)
  const [secrets, setSecrets] = useState<Record<string, string>>({})

  // An edit makes the shown plan stale, so it has to be previewed again.
  function edited() {
    plan.reset()
    apply.reset()
  }

  const input: StackApplyInput = {
    name: name.trim(),
    project: project.trim(),
    files: files.filter((f) => /\.ya?ml$/.test(f.name)),
    secrets,
  }
  const ready =
    input.name !== '' &&
    input.project !== '' &&
    secretNames.every((n) => (secrets[n] ?? '') !== '')
  const hash = preview?.plan?.hash
  const changes = preview?.plan?.changes?.filter((c) => c.action !== 'noop')
  const error = apply.error ?? plan.error

  return (
    <form
      className="grid gap-4"
      onSubmit={(e) => {
        e.preventDefault()
        plan.mutate(input)
      }}
    >
      <ModalHeader>
        <DialogTitle>{t('title')}</DialogTitle>
        <DialogDescription>{t('description')}</DialogDescription>
      </ModalHeader>
      <div className="grid gap-2 sm:grid-cols-2">
        <LabeledInput
          label={t('name')}
          value={name}
          onChange={(v) => {
            setName(v)
            edited()
          }}
        />
        <LabeledInput
          label={t('project')}
          value={project}
          onChange={(v) => {
            setProject(v)
            edited()
          }}
        />
        {secretNames.map((n) => (
          <LabeledInput
            key={n}
            type="password"
            label={t('secret', { name: n })}
            value={secrets[n] ?? ''}
            onChange={(v) => {
              setSecrets((s) => ({ ...s, [n]: v }))
              edited()
            }}
          />
        ))}
      </div>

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
        <div className="space-y-1 text-xs">
          {preview.stack_exists ? (
            <p className="text-destructive">{t('exists')}</p>
          ) : null}
          {preview.warnings?.map((w) => (
            <p key={w} className="text-muted-foreground">
              {w}
            </p>
          ))}
          {changes?.length ? (
            <ul className="max-h-48 overflow-y-auto font-mono">
              {changes.map((c) => (
                <li key={`${c.kind}/${c.name}`}>
                  {c.action} {c.kind}/{c.name}
                </li>
              ))}
            </ul>
          ) : (
            <p role="status">{t('noChanges')}</p>
          )}
        </div>
      ) : null}

      {apply.data ? (
        <p role="status" className="text-sm">
          {apply.data.pending_approval ? t('pending') : t('applied')}{' '}
          <Link to="/settings/stacks" className="underline">
            {t('openStacks')}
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
          {apply.data ? t('done') : t('cancel')}
        </Button>
        <Button
          type="submit"
          variant="outline"
          disabled={!ready || plan.isPending || waiting || apply.isPending}
        >
          {plan.isPending ? t('planning') : t('preview')}
        </Button>
        <Button
          type="button"
          disabled={
            !hash || !changes?.length || apply.isPending || Boolean(apply.data)
          }
          onClick={() => {
            if (hash) apply.mutate({ ...input, planHash: hash })
          }}
        >
          {apply.isPending ? t('applying') : t('apply')}
        </Button>
      </ModalFooter>
    </form>
  )
}

export function StackTemplateApplyDialog({
  disabled,
  ...props
}: Readonly<ApplyProps & { disabled?: boolean }>) {
  const { t } = useTranslation('stackApply')
  const [open, setOpen] = useState(false)
  return (
    <>
      <Button
        type="button"
        size="sm"
        disabled={disabled}
        onClick={() => {
          setOpen(true)
        }}
      >
        {t('open')}
      </Button>
      <ModalShell open={open} onOpenChange={setOpen} size="md">
        {open ? (
          <ApplyForm
            {...props}
            onClose={() => {
              setOpen(false)
            }}
          />
        ) : null}
      </ModalShell>
    </>
  )
}

// ref: 9afaf7333ffa
