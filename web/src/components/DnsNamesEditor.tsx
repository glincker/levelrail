import { zodResolver } from '@hookform/resolvers/zod'
import { useFieldArray, useForm } from 'react-hook-form'
import { z } from 'zod'
import { DnsGlassIcon, PlusGlassIcon, XGlassIcon } from '@thesvg/ui-react'
import { useTranslation } from 'react-i18next'
import { InfoTip } from '@/components/kit'
import type { AppDetail } from '../types/appDetail'
import { useUpdateApp } from '../queries/apps'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { FieldError } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { toast } from '@/components/ui/toast'
import { useUnsavedGuard } from '../hooks/useUnsavedGuard'

// Mirrors internal/spec.ValidateDNSNameSyntax; the server still decides.
const LABEL = /^[a-z0-9]([a-z0-9-]*[a-z0-9])?$/

const normalize = (name: string) => name.trim().toLowerCase().replace(/\.$/, '')

function schema(m: { invalid: string; duplicate: string }) {
  return z
    .object({
      names: z.array(
        z.object({
          name: z
            .string()
            .transform(normalize)
            .refine((v) => v.split('.').every((l) => LABEL.test(l)), m.invalid),
        }),
      ),
    })
    .superRefine((data, ctx) => {
      const seen = new Set<string>()
      data.names.forEach(({ name }, i) => {
        if (seen.has(name)) {
          ctx.addIssue({
            code: 'custom',
            message: m.duplicate,
            path: ['names', i, 'name'],
          })
        }
        seen.add(name)
      })
    })
}

type Values = z.infer<ReturnType<typeof schema>>

export function DnsNamesEditor({ app }: { app: AppDetail }) {
  const { t } = useTranslation('dnsNames')
  const updateApp = useUpdateApp(app.name, { inlineError: true })
  const { control, register, handleSubmit, formState, reset } = useForm<Values>(
    {
      resolver: zodResolver(
        schema({ invalid: t('invalid'), duplicate: t('duplicate') }),
      ),
      values: { names: (app.dns_names ?? []).map((name) => ({ name })) },
      resetOptions: { keepDirtyValues: true },
    },
  )
  const { fields, append, remove } = useFieldArray({ control, name: 'names' })
  const guard = useUnsavedGuard(formState.isDirty)

  const onSubmit = handleSubmit((values) => {
    updateApp.mutate(
      { name: app.name, dns_names: values.names.map((n) => n.name) },
      {
        onSuccess: () => {
          reset(values)
          toast.add({ title: t('saved'), type: 'success' })
        },
      },
    )
  })

  return (
    <Card>
      {guard}
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <DnsGlassIcon className="size-5" />
          {t('title')}
          <InfoTip>{t('tip')}</InfoTip>
        </CardTitle>
      </CardHeader>
      <CardContent>
        <form
          onSubmit={(e) => {
            void onSubmit(e)
          }}
          className="space-y-3"
        >
          {fields.length === 0 ? (
            <p className="text-sm text-muted-foreground">{t('empty')}</p>
          ) : (
            <ul className="space-y-2">
              {fields.map((field, index) => (
                <li key={field.id}>
                  <div className="flex items-center gap-2">
                    <Input
                      {...register(`names.${index}.name`)}
                      className="flex-1 font-mono"
                      spellCheck={false}
                      aria-label={t('name', { n: index + 1 })}
                      aria-invalid={!!formState.errors.names?.[index]?.name}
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
                        {t('remove', { n: index + 1 })}
                      </span>
                    </Button>
                  </div>
                  <FieldError
                    errors={[formState.errors.names?.[index]?.name]}
                  />
                </li>
              ))}
            </ul>
          )}
          <div className="flex items-center gap-2">
            <Button
              type="button"
              variant="outline"
              size="sm"
              onClick={() => {
                append({ name: '' })
              }}
            >
              <PlusGlassIcon size="1.4em" />
              {t('add')}
            </Button>
            <Button type="submit" size="sm" disabled={updateApp.isPending}>
              {updateApp.isPending ? t('saving') : t('save')}
            </Button>
          </div>
          {updateApp.isError ? (
            <Alert variant="destructive">
              <AlertDescription>{updateApp.error.message}</AlertDescription>
            </Alert>
          ) : null}
        </form>
      </CardContent>
    </Card>
  )
}

// ref: db7dbc0aba64
