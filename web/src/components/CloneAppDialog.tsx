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
  const { t } = useTranslation('newApp')
  if (!preview) return null
  const volumes = preview.data_volumes ?? []
  return (
    <div className="space-y-3 rounded-md border border-border p-3 text-xs">
      <div className="space-y-1">
        <p className="font-medium text-foreground">{t('cloneDialog.copied')}</p>
        <p className="text-muted-foreground">{preview.will_copy.join('; ')}</p>
      </div>
      <div className="space-y-1">
        <p className="font-medium text-foreground">
          {t('cloneDialog.notCopied')}
        </p>
        <p className="text-muted-foreground">
          {preview.will_not_copy.join('; ')}
        </p>
      </div>
      {volumes.length > 0 ? (
        <label className="flex items-start gap-2 text-sm">
          <Checkbox checked={copyData} onCheckedChange={onCopyData} />
          <span>
            {t('cloneDialog.copyData', { volumes: volumes.join(', ') })}
            <span className="block text-xs text-muted-foreground">
              {t('cloneDialog.copyDataHelp')}
            </span>
          </span>
        </label>
      ) : null}
      {preview.secret_names.length > 0 ? (
        <label className="flex items-start gap-2 text-sm">
          <Checkbox checked={copySecrets} onCheckedChange={onCopySecrets} />
          <span>
            {t('cloneDialog.copySecrets', {
              count: preview.secret_names.length,
            })}
            <span className="block text-xs text-muted-foreground">
              {t('cloneDialog.copySecretsHelp')}
            </span>
          </span>
        </label>
      ) : null}
      {preview.source_domains.length > 0 ? (
        <label className="flex items-start gap-2 text-sm">
          <Checkbox checked={copyDomains} onCheckedChange={onCopyDomains} />
          <span>
            {t('cloneDialog.deriveDomains', {
              domains: preview.source_domains.join(', '),
            })}
            <span className="block text-xs text-muted-foreground">
              {t('cloneDialog.deriveHelp')}
            </span>
          </span>
        </label>
      ) : null}
    </div>
  )
}

function cloneAppSchema(nameRequired: string) {
  return z.object({
    newName: z.string().trim().min(1, nameRequired),
  })
}
type CloneAppFormValues = z.infer<ReturnType<typeof cloneAppSchema>>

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
  const { t } = useTranslation('newApp')
  const {
    register,
    handleSubmit,
    formState,
    reset,
    control: form,
    setValue,
  } = useForm<CloneAppFormValues>({
    resolver: zodResolver(cloneAppSchema(t('cloneDialog.nameRequired'))),
    defaultValues: { newName: '' },
  })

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
            title: t('cloneDialog.cloned', { name, newName: cloned.name }),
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
            {t('cloneDialog.clone')}
          </DialogTrigger>
        )
      }
      focusBody
    >
      <div className="grid gap-4">
        <ModalHeader>
          <DialogTitle>{t('cloneDialog.title', { name })}</DialogTitle>
          <DialogDescription>{t('cloneDialog.description')}</DialogDescription>
        </ModalHeader>
        <form
          onSubmit={(e) => {
            void onSubmit(e)
          }}
          className="space-y-4"
        >
          <Field>
            <FieldLabel htmlFor="clone-new-name">
              {t('cloneDialog.newName')}
            </FieldLabel>
            <Input
              id="clone-new-name"
              placeholder={t('cloneDialog.newNamePlaceholder')}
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
              {t('cloneDialog.cancel')}
            </Button>
            <CopyCommandButton command={command} />
            <Button
              type="submit"
              disabled={cloneApp.isPending || nameBad || taken}
            >
              {cloneApp.isPending
                ? t('cloneDialog.cloning')
                : t('cloneDialog.cloneApp')}
            </Button>
          </ModalFooter>
        </form>
      </div>
    </ModalShell>
  )
}
