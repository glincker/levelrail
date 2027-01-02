import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { zodResolver } from '@hookform/resolvers/zod'
import { useForm } from 'react-hook-form'
import { z } from 'zod'
import { TriangleAlertGlassIcon, UploadGlassIcon } from '@thesvg/ui-react'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Textarea } from '@/components/ui/textarea'
import { Field, FieldError, FieldLabel } from '@/components/ui/field'
import { toast } from '@/components/ui/toast'
import { useImportCustomTemplate } from '../queries/customTemplates'
import {
  TEMPLATE_ID_RE,
  TEMPLATE_VAR_RE,
  importTemplateMaxBytes,
  parseVariables,
  slugifyTemplateId,
} from '../lib/importTemplate'
import { useTextFilePick } from '../hooks/useTextFilePick'

const schema = z.object({
  id: z.string().trim().regex(TEMPLATE_ID_RE, 'idInvalid'),
  name: z.string().trim().min(1, 'nameRequired'),
  description: z.string().trim().optional(),
  compose: z.string().trim().min(1, 'composeRequired'),
  variables: z
    .string()
    .refine((v) => parseVariables(v).every((n) => TEMPLATE_VAR_RE.test(n)), {
      message: 'variablesInvalid',
    }),
})
type FormValues = z.infer<typeof schema>

const EMPTY: FormValues = {
  id: '',
  name: '',
  description: '',
  compose: '',
  variables: '',
}

// Saves an operator-written compose file as a custom template. It never
// deploys anything; the template then shows under "Your templates".
export function ImportTemplateDialog() {
  const formId = useId()
  const { t } = useTranslation('templates')
  const [open, setOpen] = useState(false)
  const [fileError, setFileError] = useState(false)
  const importTemplate = useImportCustomTemplate()
  const picker = useTextFilePick()
  const { register, handleSubmit, formState, reset, setValue } =
    useForm<FormValues>({
      resolver: zodResolver(schema),
      defaultValues: EMPTY,
    })

  // Closing keeps what was typed: Escape or a stray click must not lose a paste.
  function handleOpenChange(next: boolean) {
    setOpen(next)
    if (!next) {
      importTemplate.reset()
      setFileError(false)
      picker.setError(null)
    }
  }

  async function onFile(file: File | undefined) {
    if (!file) return
    if (file.size > importTemplateMaxBytes()) {
      setFileError(true)
      picker.setError(null)
      return
    }
    setFileError(false)
    const text = await picker.read(file, importTemplateMaxBytes())
    if (text !== null)
      setValue('compose', text, {
        shouldDirty: true,
        shouldValidate: true,
      })
  }

  const onSubmit = handleSubmit((values) => {
    const variables = parseVariables(values.variables)
    importTemplate.mutate(
      {
        id: values.id.trim(),
        name: values.name.trim(),
        description: values.description?.trim() || undefined,
        compose_yaml: values.compose,
        variables: variables.length > 0 ? variables : undefined,
      },
      {
        onSuccess: () => {
          toast.add({
            title: t('importTemplate.success', { name: values.name.trim() }),
            type: 'success',
          })
          reset(EMPTY)
          handleOpenChange(false)
        },
      },
    )
  })

  const err = (key: keyof FormValues): { message?: string }[] => {
    const m: unknown = formState.errors[key]?.message
    if (typeof m !== 'string') return []
    switch (m) {
      case 'idInvalid':
        return [{ message: t('importTemplate.idInvalid') }]
      case 'nameRequired':
        return [{ message: t('importTemplate.nameRequired') }]
      case 'composeRequired':
        return [{ message: t('importTemplate.composeRequired') }]
      case 'variablesInvalid':
        return [{ message: t('importTemplate.variablesInvalid') }]
      default:
        return [{ message: m }]
    }
  }

  return (
    <>
      <Button
        type="button"
        variant="outline"
        size="sm"
        onClick={() => {
          handleOpenChange(true)
        }}
      >
        <UploadGlassIcon className="size-5" aria-hidden="true" />
        {t('importTemplate.button')}
      </Button>
      <ModalShell
        open={open}
        onOpenChange={handleOpenChange}
        size="md"
        keepOpenOnOutsidePress={formState.isDirty}
        title={t('importTemplate.title')}
        subtitle={t('importTemplate.description')}
        focusBody
      >
        <div className="grid gap-4">
          <form
            id={formId}
            onSubmit={(e) => {
              void onSubmit(e)
            }}
            className="space-y-3"
          >
            <div className="flex gap-2">
              <Field>
                <FieldLabel htmlFor="import-template-name">
                  {t('importTemplate.nameLabel')}
                </FieldLabel>
                <Input
                  id="import-template-name"
                  {...register('name', {
                    onChange: (e: React.ChangeEvent<HTMLInputElement>) => {
                      if (!formState.dirtyFields.id) {
                        setValue('id', slugifyTemplateId(e.target.value))
                      }
                    },
                  })}
                />
                <FieldError errors={err('name')} />
              </Field>
              <Field>
                <FieldLabel htmlFor="import-template-id">
                  {t('importTemplate.idLabel')}
                </FieldLabel>
                <Input
                  id="import-template-id"
                  className="font-mono"
                  {...register('id')}
                />
                <FieldError errors={err('id')} />
              </Field>
            </div>
            <Field>
              <FieldLabel htmlFor="import-template-description">
                {t('importTemplate.descriptionLabel')}
              </FieldLabel>
              <Input
                id="import-template-description"
                {...register('description')}
              />
            </Field>
            <Field>
              <FieldLabel htmlFor="import-template-file">
                {t('importTemplate.fileLabel')}
              </FieldLabel>
              <Input
                id="import-template-file"
                type="file"
                accept=".yml,.yaml,text/yaml,text/plain"
                onChange={(e) => {
                  void onFile(e.target.files?.[0])
                }}
              />
              {fileError ? (
                <p role="alert" className="text-sm text-destructive">
                  {t('importTemplate.tooLarge')}
                </p>
              ) : null}
              {picker.error ? (
                <p role="alert" className="text-sm text-destructive">
                  {picker.error}
                </p>
              ) : null}
            </Field>
            <Field>
              <FieldLabel htmlFor="import-template-compose">
                {t('importTemplate.composeLabel')}
              </FieldLabel>
              <Textarea
                id="import-template-compose"
                rows={8}
                className="font-mono text-xs"
                placeholder={t('importTemplate.composePlaceholder')}
                {...register('compose')}
              />
              <FieldError errors={err('compose')} />
            </Field>
            <Field>
              <FieldLabel htmlFor="import-template-variables">
                {t('importTemplate.variablesLabel')}
              </FieldLabel>
              <Input
                id="import-template-variables"
                className="font-mono"
                placeholder={t('importTemplate.variablesPlaceholder')}
                {...register('variables')}
              />
              <FieldError errors={err('variables')} />
            </Field>

            {importTemplate.isError ? (
              <p
                role="alert"
                className="flex items-start gap-1.5 text-sm text-destructive"
              >
                <TriangleAlertGlassIcon
                  className="mt-0.5 size-6 shrink-0 text-tone-warning"
                  aria-hidden="true"
                />
                {importTemplate.error.message}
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
                {t('importTemplate.cancel')}
              </Button>
              <Button
                type="submit"
                form={formId}
                disabled={importTemplate.isPending}
              >
                {importTemplate.isPending
                  ? t('importTemplate.submitting')
                  : t('importTemplate.submit')}
              </Button>
            </ModalFooter>
          </form>
        </div>
      </ModalShell>
    </>
  )
}
