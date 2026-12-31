import { zodResolver } from '@hookform/resolvers/zod'
import { useFieldArray, useForm } from 'react-hook-form'
import { z } from 'zod'
import { PlusGlassIcon, TagGlassIcon, XGlassIcon } from '@thesvg/ui-react'
import { useTranslation } from 'react-i18next'
import { InfoTip } from '@/components/kit'
import type { AppDetail } from '../types/appDetail'
import { useUpdateApp } from '../queries/apps'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Field, FieldError, FieldGroup } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { useRestartRequiredToast } from '../hooks/useRestartRequiredToast'
import { useUnsavedGuard } from '../hooks/useUnsavedGuard'
import { SaveEffect } from './SaveEffect'

// Mirrors internal/spec.ReservedLabelPrefix (internal/spec/labels.go)
// exactly: the platform's own reserved Docker label namespace, kept out
// of operator hands so it stays open for this platform's own bookkeeping
// labels later. Not the product name, so the no-hardcoded-brand-string
// rule doesn't apply here, and it's fine as a plain literal on this side
// too; internal/spec.ValidateLabels is still the real enforcement, this
// is just an early, friendlier error before a round trip to the server.
const RESERVED_LABEL_PREFIX = 'platform-reserved.'

interface LabelMessages {
  required: string
  duplicate: string
  reserved: string
}

function labelsSchema(messages: LabelMessages) {
  return z
    .object({
      labels: z.array(
        z.object({
          key: z.string().trim().min(1, messages.required),
          value: z.string(),
        }),
      ),
    })
    .superRefine((data, ctx) => {
      const seen = new Set<string>()
      data.labels.forEach((l, index) => {
        const key = l.key.trim()
        if (key && seen.has(key)) {
          ctx.addIssue({
            code: 'custom',
            message: messages.duplicate,
            path: ['labels', index, 'key'],
          })
        }
        seen.add(key)
        if (key.startsWith(RESERVED_LABEL_PREFIX)) {
          ctx.addIssue({
            code: 'custom',
            message: messages.reserved,
            path: ['labels', index, 'key'],
          })
        }
      })
    })
}

type LabelsFormValues = z.infer<ReturnType<typeof labelsSchema>>

function toFieldValues(
  labels?: Record<string, string>,
): { key: string; value: string }[] {
  return Object.entries(labels ?? {}).map(([key, value]) => ({ key, value }))
}

// Same add/remove-list, full-replace-PUT pattern EnvEditor/
// ResourceLimitsEditor already establish, bound to AppDetail.labels
// instead of .env. A deliberately separate component from EnvEditor
// rather than a generalized "key-value editor" both share: EnvEditor is
// under active work elsewhere for an unrelated unified-env-var-UI
// feature, and touching it here for a shared abstraction would risk a
// merge collision for no real gain, this editor is small enough that a
// little duplicated row-editor boilerplate is the safer trade.
export function LabelsEditor({ app }: { app: AppDetail }) {
  const { t: tp } = useTranslation('appPages')
  const { t } = useTranslation('uiShared', { keyPrefix: 'labelsEditor' })
  const updateApp = useUpdateApp(app.name, { inlineError: true })
  const notifyRestartRequired = useRestartRequiredToast()
  const { control, register, handleSubmit, formState, reset, getValues } =
    useForm<LabelsFormValues>({
      resolver: zodResolver(
        labelsSchema({
          required: t('keyRequired'),
          duplicate: t('keyDuplicate'),
          reserved: t('keyReserved', { prefix: RESERVED_LABEL_PREFIX }),
        }),
      ),
      values: { labels: toFieldValues(app.labels) },
      resetOptions: { keepDirtyValues: true },
    })
  const { fields, append, remove } = useFieldArray({
    control,
    name: 'labels',
  })
  const unsavedGuard = useUnsavedGuard(formState.isDirty)

  const onSubmit = handleSubmit((values) => {
    const submitted = getValues()
    const labels: Record<string, string> = {}
    for (const l of values.labels) {
      labels[l.key.trim()] = l.value
    }
    updateApp.mutate(
      { name: app.name, labels },
      {
        onSuccess: () => {
          reset(submitted)
          // Docker labels are set at container creation, so a restart is needed.
          notifyRestartRequired(app.name, t('saved'))
        },
      },
    )
  })

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <TagGlassIcon className="size-5" />
          {t('title')}
          <InfoTip>
            {tp('resources.tips.labels')}{' '}
            {t('reservedTip', { prefix: RESERVED_LABEL_PREFIX })}
          </InfoTip>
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
            <FieldGroup className="gap-2">
              {fields.map((field, index) => (
                <Field key={field.id} orientation="responsive">
                  <div className="flex-1">
                    <Input
                      {...register(`labels.${index}.key`)}
                      className="font-mono"
                      placeholder={t('keyPlaceholder')}
                      aria-label={t('keyLabel')}
                    />
                    <FieldError
                      errors={
                        formState.errors.labels?.[index]?.key
                          ? [formState.errors.labels[index]?.key]
                          : undefined
                      }
                    />
                  </div>
                  <div className="flex flex-1 items-start gap-2">
                    <Input
                      {...register(`labels.${index}.value`)}
                      className="flex-1 font-mono"
                      placeholder={t('valuePlaceholder')}
                      aria-label={t('valueLabel')}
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
                      <span className="sr-only">{t('remove')}</span>
                    </Button>
                  </div>
                </Field>
              ))}
            </FieldGroup>
          )}
          <div className="flex items-center gap-2 pt-1">
            <Button
              type="button"
              variant="outline"
              size="sm"
              onClick={() => {
                append({ key: '', value: '' })
              }}
            >
              <PlusGlassIcon size="1.4em" />
              {t('add')}
            </Button>
            <Button type="submit" size="sm" disabled={updateApp.isPending}>
              {updateApp.isPending ? t('saving') : t('save')}
            </Button>
            <SaveEffect setting="appLabels" dirty={formState.isDirty} />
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
