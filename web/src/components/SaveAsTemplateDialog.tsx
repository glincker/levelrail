import { useState } from 'react'
import type { DialogControl } from './dialogControl'
import { zodResolver } from '@hookform/resolvers/zod'
import { useForm } from 'react-hook-form'
import { z } from 'zod'
import {
  CircleCheckGlassIcon,
  PackageGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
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
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Textarea } from '@/components/ui/textarea'
import { Field, FieldError, FieldLabel } from '@/components/ui/field'
import { toast } from '@/components/ui/toast'
import { useSaveAppAsTemplate } from '../queries/customTemplates'
import type { CustomTemplateDetail } from '../queries/customTemplates'

const saveAsTemplateSchema = z.object({
  name: z.string().trim().min(1, 'Name is required'),
  description: z.string().trim().optional(),
})
type SaveAsTemplateFormValues = z.infer<typeof saveAsTemplateSchema>

// Shown after the save succeeds: which env keys need a real value.
// No secret value is ever captured, only the key names.
function SavedTemplateSummary({ result }: { result: CustomTemplateDetail }) {
  const keys = result.required_env_keys ?? []
  return (
    <div className="space-y-3">
      <Alert>
        <CircleCheckGlassIcon
          className="text-tone-success"
          size="1.4em"
          aria-hidden="true"
        />
        <AlertDescription>
          &ldquo;{result.name}&rdquo; is saved. It now appears under &ldquo;Your
          templates&rdquo; in the template marketplace, ready to deploy again.
        </AlertDescription>
      </Alert>
      <div className="space-y-1.5 rounded-md border border-border p-3 text-sm">
        <p className="font-medium text-foreground">
          {keys.length > 0
            ? `${keys.length} env var${keys.length === 1 ? '' : 's'} will need a value`
            : 'No secret values were captured'}
        </p>
        <p className="text-xs text-muted-foreground">
          Secret, database, and vault-backed env values are never copied into a
          template, only the key name. Deploying this template will ask for a
          real value before it can start, the same way a built-in catalog entry
          that needs configuration already does.
        </p>
        {keys.length > 0 ? (
          <div className="flex flex-wrap gap-1.5 pt-1">
            {keys.map((key) => (
              <Badge key={key} variant="outline" className="font-mono text-xs">
                {key}
              </Badge>
            ))}
          </div>
        ) : null}
      </div>
    </div>
  )
}

// One app's save-as-template action, next to CloneAppDialog. Unlike
// clone, this never creates another app or navigates away; the dialog
// shows the result in place until dismissed.
export function SaveAsTemplateDialog({
  appName,
  control,
}: {
  appName: string
  control?: DialogControl
}) {
  const [internalOpen, setInternalOpen] = useState(false)
  const open = control?.open ?? internalOpen
  const setOpen = (next: boolean) => {
    setInternalOpen(next)
    control?.onOpenChange?.(next)
  }
  const saveAsTemplate = useSaveAppAsTemplate()
  const { register, handleSubmit, formState, reset } =
    useForm<SaveAsTemplateFormValues>({
      resolver: zodResolver(saveAsTemplateSchema),
      defaultValues: { name: appName, description: '' },
    })

  function handleOpenChange(next: boolean) {
    setOpen(next)
    if (!next) {
      reset({ name: appName, description: '' })
      saveAsTemplate.reset()
    }
  }

  const onSubmit = handleSubmit((values) => {
    saveAsTemplate.mutate(
      {
        appName,
        request: {
          name: values.name.trim(),
          description: values.description?.trim() || undefined,
        },
      },
      {
        onSuccess: () => {
          toast.add({
            title: `Saved "${values.name.trim()}" as a template.`,
            type: 'success',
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
            <PackageGlassIcon className="size-5" aria-hidden="true" />
            Save as template
          </DialogTrigger>
        )
      }
      focusBody
    >
      <div className="grid gap-4">
        {saveAsTemplate.data ? (
          <>
            <ModalHeader>
              <DialogTitle>Template saved</DialogTitle>
              <DialogDescription>
                &ldquo;{appName}&rdquo;&apos;s current configuration is now a
                reusable template.
              </DialogDescription>
            </ModalHeader>
            <SavedTemplateSummary result={saveAsTemplate.data} />
            <ModalFooter>
              <Button
                type="button"
                onClick={() => {
                  handleOpenChange(false)
                }}
              >
                Done
              </Button>
            </ModalFooter>
          </>
        ) : (
          <>
            <ModalHeader>
              <DialogTitle>
                Save &ldquo;{appName}&rdquo; as a template
              </DialogTitle>
              <DialogDescription>
                Captures this app&apos;s image, ports, env, volumes, command,
                health check, and limits as a one-click template you or a
                teammate can deploy again. Secret, database, and vault-backed
                env values are never captured, only their key names.
              </DialogDescription>
            </ModalHeader>
            <form
              onSubmit={(e) => {
                void onSubmit(e)
              }}
              className="space-y-4"
            >
              <Field>
                <FieldLabel htmlFor="save-as-template-name">
                  Template name
                </FieldLabel>
                <Input id="save-as-template-name" {...register('name')} />
                <FieldError errors={[formState.errors.name]} />
              </Field>

              <Field>
                <FieldLabel htmlFor="save-as-template-description">
                  Description (optional)
                </FieldLabel>
                <Textarea
                  id="save-as-template-description"
                  rows={3}
                  placeholder="What this stack is, so a teammate recognizes it later"
                  {...register('description')}
                />
              </Field>

              {saveAsTemplate.isError ? (
                <p
                  role="alert"
                  className="flex items-start gap-1.5 text-sm text-destructive"
                >
                  <TriangleAlertGlassIcon
                    className="mt-0.5 size-6 shrink-0 text-tone-warning"
                    aria-hidden="true"
                  />
                  {saveAsTemplate.error.message}
                </p>
              ) : null}

              <ModalFooter>
                <Button
                  type="button"
                  variant="outline"
                  onClick={() => {
                    handleOpenChange(false)
                  }}
                >
                  Cancel
                </Button>
                <Button type="submit" disabled={saveAsTemplate.isPending}>
                  {saveAsTemplate.isPending ? 'Saving...' : 'Save template'}
                </Button>
              </ModalFooter>
            </form>
          </>
        )}
      </div>
    </ModalShell>
  )
}
