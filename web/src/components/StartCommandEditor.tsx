import { zodResolver } from '@hookform/resolvers/zod'
import {
  useFieldArray,
  useForm,
  type Control,
  type FieldErrors,
  type UseFormRegister,
} from 'react-hook-form'
import { z } from 'zod'
import { PlusGlassIcon, TerminalGlassIcon, XGlassIcon } from '@thesvg/ui-react'
import { useTranslation } from 'react-i18next'
import { InfoTip } from '@/components/kit'
import type { AppDetail } from '../types/appDetail'
import { useUpdateApp } from '../queries/apps'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { FieldError } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { useRestartRequiredToast } from '../hooks/useRestartRequiredToast'
import { useUnsavedGuard } from '../hooks/useUnsavedGuard'
import { SaveEffect } from './SaveEffect'

function schema(programRequired: string) {
  return z
    .object({
      entrypoint: z.array(z.object({ arg: z.string() })),
      command: z.array(z.object({ arg: z.string() })),
    })
    .superRefine((data, ctx) => {
      if (data.entrypoint[0]?.arg === '') {
        ctx.addIssue({
          code: 'custom',
          message: programRequired,
          path: ['entrypoint', 0, 'arg'],
        })
      }
    })
}

type Values = z.infer<ReturnType<typeof schema>>
type ListName = keyof Values

const toRows = (args?: string[]) => (args ?? []).map((arg) => ({ arg }))

function ArgList({
  name,
  control,
  register,
  errors,
}: Readonly<{
  name: ListName
  control: Control<Values>
  register: UseFormRegister<Values>
  errors: FieldErrors<Values>
}>) {
  const { t } = useTranslation('startCommand')
  const { fields, append, remove } = useFieldArray({ control, name })
  return (
    <fieldset className="space-y-2">
      <legend className="text-sm font-medium">{t(`${name}.title`)}</legend>
      <p className="text-xs text-muted-foreground">{t(`${name}.help`)}</p>
      {fields.length === 0 ? (
        <p className="text-sm text-muted-foreground">{t('imageDefault')}</p>
      ) : (
        <ol className="space-y-2">
          {fields.map((field, index) => (
            <li key={field.id}>
              <div className="flex items-center gap-2">
                <Input
                  {...register(`${name}.${index}.arg`)}
                  className="flex-1 font-mono"
                  spellCheck={false}
                  aria-label={t(`${name}.argument`, { n: index + 1 })}
                />
                <Button
                  type="button"
                  variant="ghost"
                  size="icon-sm"
                  onClick={() => {
                    remove(index)
                  }}
                >
                  <XGlassIcon size="1.4em" />
                  <span className="sr-only">
                    {t(`${name}.remove`, { n: index + 1 })}
                  </span>
                </Button>
              </div>
              <FieldError errors={[errors[name]?.[index]?.arg]} />
            </li>
          ))}
        </ol>
      )}
      <Button
        type="button"
        variant="outline"
        size="sm"
        onClick={() => {
          append({ arg: '' })
        }}
      >
        <PlusGlassIcon size="1.4em" />
        {t(`${name}.add`)}
      </Button>
    </fieldset>
  )
}

export function StartCommandEditor({ app }: { app: AppDetail }) {
  const { t } = useTranslation('startCommand')
  const updateApp = useUpdateApp(app.name, { inlineError: true })
  const notifyRestartRequired = useRestartRequiredToast()
  const { control, register, handleSubmit, formState, reset, getValues } =
    useForm<Values>({
      resolver: zodResolver(schema(t('programRequired'))),
      values: {
        entrypoint: toRows(app.entrypoint),
        command: toRows(app.command),
      },
      resetOptions: { keepDirtyValues: true },
    })
  const unsavedGuard = useUnsavedGuard(formState.isDirty)

  const onSubmit = handleSubmit((values) => {
    const submitted = getValues()
    updateApp.mutate(
      {
        name: app.name,
        // An empty list clears the override, so the image default runs.
        entrypoint: values.entrypoint.map((r) => r.arg),
        command: values.command.map((r) => r.arg),
      },
      {
        onSuccess: () => {
          reset(submitted)
          notifyRestartRequired(app.name, t('saved'))
        },
      },
    )
  })

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <TerminalGlassIcon className="size-5" />
          {t('title')}
          <InfoTip>{t('tip')}</InfoTip>
        </CardTitle>
      </CardHeader>
      <CardContent>
        <form
          onSubmit={(e) => {
            void onSubmit(e)
          }}
          className="space-y-4"
        >
          <ArgList
            name="entrypoint"
            control={control}
            register={register}
            errors={formState.errors}
          />
          <ArgList
            name="command"
            control={control}
            register={register}
            errors={formState.errors}
          />
          <div className="flex items-center gap-2">
            <Button type="submit" size="sm" disabled={updateApp.isPending}>
              {updateApp.isPending ? t('saving') : t('save')}
            </Button>
            <SaveEffect setting="appCommand" dirty={formState.isDirty} />
          </div>
          {updateApp.isError ? (
            <Alert variant="destructive">
              <AlertDescription>{updateApp.error.message}</AlertDescription>
            </Alert>
          ) : null}
        </form>
      </CardContent>
      {unsavedGuard}
    </Card>
  )
}

// ref: d3cdd2322930
