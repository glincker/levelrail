import { useState } from 'react'
import { CopyCommandButton } from './CopyCommandButton'
import { activeClient } from '../lib/cliCommand'
import { cloneAppCommand } from '../lib/createCommands'
import type { DialogControl } from './dialogControl'
import { zodResolver } from '@hookform/resolvers/zod'
import { useForm, useWatch } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { WhyDisabled } from './WhyDisabled'
import { z } from 'zod'
import { useNavigate } from '@tanstack/react-router'
import { CopyGlassIcon, TriangleAlertGlassIcon } from '@thesvg/ui-react'
import {
  DialogDescription,
  DialogTitle,
  DialogTrigger,
} from '@/components/ui/dialog'
import {
  ModalFooter,
  ModalHeader,
  ModalShell,
} from '@/components/ui/modal-shell'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Field, FieldError, FieldLabel } from '@/components/ui/field'
import { toast } from '@/components/ui/toast'
import { useCloneApp, useClonePreview } from '../queries/apps'
import type { ClonePreview } from '../queries/apps'
import { Checkbox } from '@/components/ui/checkbox'
import { useNameFree } from '../hooks/useNameFree'
import { appNameProblem } from '../lib/appName'
import { AppNameHint } from './AppNameHint'

// Mirrors CreateAppFields' name validation exactly (non-empty, trimmed):
// a sanity check for fast feedback, not a substitute for the server's
// own validation. The real conflict check (a name that already exists,
// including cloning onto the source's own name) only ever happens
// server-side, in handleCloneApp, and its 409 surfaces below the same
// way DeleteAppDialog/MoveToProjectDialog show their own mutation
// errors.
function CloneOptions({
  preview,
  copySecrets,
  onCopySecrets,
  copyDomains,
  onCopyDomains,
  copyData,
  onCopyData,
}: {
  preview: ClonePreview | undefined
  copySecrets: boolean
  onCopySecrets: (next: boolean) => void
  copyDomains: boolean
  onCopyDomains: (next: boolean) => void
  copyData: boolean
  onCopyData: (next: boolean) => void
}) {
  if (!preview) return null
  const volumes = preview.data_volumes ?? []
  return (
    <div className="space-y-3 rounded-md border border-border p-3 text-xs">
      <div className="space-y-1">
        <p className="font-medium text-foreground">Copied</p>
        <p className="text-muted-foreground">{preview.will_copy.join('; ')}</p>
      </div>
      <div className="space-y-1">
        <p className="font-medium text-foreground">Not copied</p>
        <p className="text-muted-foreground">
          {preview.will_not_copy.join('; ')}
        </p>
      </div>
      {volumes.length > 0 ? (
        <label className="flex items-start gap-2 text-sm">
          <Checkbox checked={copyData} onCheckedChange={onCopyData} />
          <span>
            Copy volume data ({volumes.join(', ')})
            <span className="block text-xs text-muted-foreground">
              The clone starts once the copy ends. A running app may be copied
              mid write; stop it first for a consistent copy.
            </span>
          </span>
        </label>
      ) : null}
      {preview.secret_names.length > 0 ? (
        <label className="flex items-start gap-2 text-sm">
          <Checkbox checked={copySecrets} onCheckedChange={onCopySecrets} />
          <span>
            Copy {preview.secret_names.length} secret value
            {preview.secret_names.length === 1 ? '' : 's'}
            <span className="block text-xs text-muted-foreground">
              Re-encrypted for the clone, never shown. Off by default: names are
              copied, values stay empty.
            </span>
          </span>
        </label>
      ) : null}
      {preview.source_domains.length > 0 ? (
        <label className="flex items-start gap-2 text-sm">
          <Checkbox checked={copyDomains} onCheckedChange={onCopyDomains} />
          <span>
            Derive new domains from {preview.source_domains.join(', ')}
            <span className="block text-xs text-muted-foreground">
              Adds the new app name to the first label. Off by default: the
              clone starts with no domains.
            </span>
          </span>
        </label>
      ) : null}
    </div>
  )
}

const cloneAppSchema = z.object({
  newName: z.string().trim().min(1, 'Name is required'),
})
type CloneAppFormValues = z.infer<typeof cloneAppSchema>

// One app's clone action, split out of routes/apps/$name.tsx's header
// the same way RestartAppButton/DeleteAppDialog are. POST
// /api/v1/apps/{name}/clone (internal/api/apps_clone.go's handleCloneApp)
// duplicates image/port/env/resource limits/health checks/deploy
// strategy/replicas/project into a brand new app; it deliberately does
// not carry over domains, node placement, or secret values, see that
// handler's own doc comment for the full reasoning. This dialog's
// description names that boundary up front so cloning an app with a
// live domain or secrets doesn't read as silently incomplete.
//
// On success, navigates to the new app's own detail page, the same
// success shape CreateAppFields already establishes for a brand-new
// app.
export function CloneAppDialog({
  name,
  control,
}: {
  name: string
  control?: DialogControl
}) {
  const [internalOpen, setInternalOpen] = useState(false)
  const open = control?.open ?? internalOpen
  const setOpen = (next: boolean) => {
    setInternalOpen(next)
    control?.onOpenChange?.(next)
  }
  const navigate = useNavigate()
  const cloneApp = useCloneApp()
  const preview = useClonePreview(name, open)
  const [copySecrets, setCopySecrets] = useState(false)
  const [copyDomains, setCopyDomains] = useState(false)
  const [copyData, setCopyData] = useState(false)
  const {
    register,
    handleSubmit,
    formState,
    reset,
    control: form,
    setValue,
  } = useForm<CloneAppFormValues>({
    resolver: zodResolver(cloneAppSchema),
    defaultValues: { newName: '' },
  })

  const { t } = useTranslation('newApp')
  const newName = useWatch({ control: form, name: 'newName' }).trim()
  const nameBad = appNameProblem(newName) !== null
  const taken = useNameFree('app', newName, open && !nameBad) === false

  function handleOpenChange(next: boolean) {
    setOpen(next)
    if (!next) {
      reset({ newName: '' })
      setCopySecrets(false)
      setCopyDomains(false)
      setCopyData(false)
      cloneApp.reset()
    }
  }

  const command =
    nameBad || taken
      ? null
      : cloneAppCommand(activeClient(), {
          source: name,
          newName: newName.trim(),
          copySecrets,
          copyData,
          domainSuffix: copyDomains ? newName.trim() : undefined,
        })

  const onSubmit = handleSubmit((values) => {
    if (nameBad || taken) return
    cloneApp.mutate(
      {
        name,
        newName: values.newName.trim(),
        options: {
          copySecrets,
          copyData,
          domainSuffix: copyDomains ? values.newName.trim() : undefined,
        },
      },
      {
        onSuccess: (cloned) => {
          setOpen(false)
          toast.add({
            title: `App "${name}" cloned to "${cloned.name}".`,
            type: 'success',
          })
          void navigate({
            to: '/apps/$name',
            params: { name: cloned.name },
          })
        },
      },
    )
  })

  return (
    <ModalShell
      open={open}
      onOpenChange={handleOpenChange}
      size="sm"
      trigger={
        control?.hideTrigger ? null : (
          <DialogTrigger
            render={<Button type="button" variant="outline" size="sm" />}
          >
            <CopyGlassIcon className="size-5" aria-hidden="true" />
            Clone
          </DialogTrigger>
        )
      }
      focusBody
    >
      <div className="grid gap-4">
        <ModalHeader>
          <DialogTitle>Clone &ldquo;{name}&rdquo;</DialogTitle>
          <DialogDescription>
            Copies the app&apos;s configuration into a new app. Cloning never
            starts a deploy, so approvals and freeze windows apply when you
            first deploy the clone.
          </DialogDescription>
        </ModalHeader>
        <form
          onSubmit={(e) => {
            void onSubmit(e)
          }}
          className="space-y-4"
        >
          <Field>
            <FieldLabel htmlFor="clone-new-name">New app name</FieldLabel>
            <Input
              id="clone-new-name"
              placeholder="e.g. web-staging"
              {...register('newName')}
            />
            <FieldError errors={[formState.errors.newName]} />
            <AppNameHint
              value={newName}
              onUse={(next) => {
                setValue('newName', next)
              }}
            />
            {taken ? (
              <FieldError>
                {t('fields.nameTaken', { name: newName })}
              </FieldError>
            ) : null}
          </Field>

          <CloneOptions
            preview={preview.data}
            copySecrets={copySecrets}
            onCopySecrets={setCopySecrets}
            copyDomains={copyDomains}
            onCopyDomains={setCopyDomains}
            copyData={copyData}
            onCopyData={setCopyData}
          />

          {cloneApp.isError ? (
            <p
              role="alert"
              className="flex items-start gap-1.5 text-sm text-destructive"
            >
              <TriangleAlertGlassIcon
                className="mt-0.5 size-6 shrink-0 text-tone-warning"
                aria-hidden="true"
              />
              {cloneApp.error.message}
            </p>
          ) : null}

          <ModalFooter
            status={
              <WhyDisabled
                reasons={[
                  taken && 'nameTaken',
                  nameBad && (newName.trim() === '' ? 'name' : 'nameInvalid'),
                ]}
              />
            }
          >
            <Button
              type="button"
              variant="outline"
              onClick={() => {
                handleOpenChange(false)
              }}
            >
              Cancel
            </Button>
            <CopyCommandButton command={command} />
            <Button
              type="submit"
              disabled={cloneApp.isPending || nameBad || taken}
            >
              {cloneApp.isPending ? 'Cloning...' : 'Clone app'}
            </Button>
          </ModalFooter>
        </form>
      </div>
    </ModalShell>
  )
}
