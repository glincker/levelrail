import { zodResolver } from '@hookform/resolvers/zod'
import { useState } from 'react'
import { useForm, useWatch } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { z } from 'zod'
import { GitBranchGlassIcon, TrashGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import {
  Field,
  FieldError,
  FieldGroup,
  FieldLabel,
} from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { toast } from '@/components/ui/toast'
import { envKeyProblem } from '../lib/formChecks'
import { EnvOverrideWarnings } from './EnvOverrideWarnings'
import { FieldProblem } from './FieldProblem'
import {
  useClearAppPreviewEnvOverride,
  useSetAppPreviewEnvOverride,
} from '../queries/appPreviewEnv'
import { PreviewEnvExcludeRow } from './PreviewEnvExcludeRow'

const previewEnvOverrideSchema = z.object({
  key: z.string().trim().min(1, 'overrideForm.keyRequired'),
  value: z.string().min(1, 'overrideForm.valueRequired'),
})

type PreviewEnvOverrideFormValues = z.infer<typeof previewEnvOverrideSchema>

// Declares (or removes) one env var's preview-specific value, applied on
// top of this app's own env only when a preview environment is next
// created from it (a pull request opened or synchronized against a
// preview-enabled, git-connected app). Every other env var not listed
// here still inherits from this app exactly as before. Deliberately not
// built on EnvEditor: this writes through a different endpoint
// (PUT/DELETE .../preview-env/{key}) and never touches this app's own
// running deploy.
export function PreviewEnvOverridesEditor({
  appName,
  overrides,
  envKeys,
}: {
  appName: string
  overrides: Record<string, string> | undefined
  envKeys: string[]
}) {
  const setOverride = useSetAppPreviewEnvOverride(appName)
  const clearOverride = useClearAppPreviewEnvOverride(appName)
  const { t } = useTranslation('envEditor')
  const [removing, setRemoving] = useState<string | null>(null)
  const { register, handleSubmit, formState, reset, control } =
    useForm<PreviewEnvOverrideFormValues>({
      resolver: zodResolver(previewEnvOverrideSchema),
      defaultValues: { key: '', value: '' },
    })

  const keyProblem = envKeyProblem(useWatch({ control, name: 'key' }).trim())

  const onSubmit = handleSubmit((values) => {
    if (keyProblem) return
    setOverride.mutate(
      { key: values.key.trim(), value: values.value },
      {
        onSuccess: () => {
          reset({ key: '', value: '' })
          toast.add({ title: t('previewOverrides.saved'), type: 'success' })
        },
      },
    )
  })

  const entries = Object.entries(overrides ?? {})

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <GitBranchGlassIcon className="size-5" />
          {t('previewOverrides.title')}
        </CardTitle>
        <CardDescription>{t('previewOverrides.description')}</CardDescription>
      </CardHeader>
      <CardContent>
        {entries.length > 0 ? (
          <ul className="mb-4 divide-y divide-border">
            {entries.map(([key, value]) => (
              <li
                key={key}
                className="flex items-center justify-between gap-2 py-2 text-sm first:pt-0 last:pb-0"
              >
                <span className="font-mono">
                  {key}
                  <span className="ml-2 text-muted-foreground">{value}</span>
                </span>
                <Button
                  type="button"
                  variant="ghost"
                  size="icon-sm"
                  disabled={clearOverride.isPending}
                  onClick={() => {
                    clearOverride.reset()
                    setRemoving(key)
                  }}
                  aria-label={t('previewOverrides.removeAria', { key })}
                >
                  <TrashGlassIcon className="size-5 text-muted-foreground" />
                </Button>
              </li>
            ))}
          </ul>
        ) : null}
        <form
          onSubmit={(e) => {
            void onSubmit(e)
          }}
        >
          <FieldGroup className="grid gap-3 sm:grid-cols-[minmax(0,1fr)_minmax(0,1fr)_auto] sm:items-start">
            <Field>
              <FieldLabel htmlFor="preview-env-key">
                {t('overrideForm.envVar')}
              </FieldLabel>
              <Input
                id="preview-env-key"
                className="font-mono"
                placeholder="SHARED"
                autoComplete="off"
                autoCapitalize="off"
                spellCheck={false}
                aria-invalid={keyProblem !== null}
                {...register('key')}
              />
              <FieldProblem problem={keyProblem} />
              <FieldError
                errors={
                  formState.errors.key?.message
                    ? [{ message: t(formState.errors.key.message) }]
                    : undefined
                }
              />
            </Field>
            <Field>
              <FieldLabel htmlFor="preview-env-value">
                {t('previewOverrides.value')}
              </FieldLabel>
              <Input
                id="preview-env-value"
                className="font-mono"
                placeholder="preview-value"
                autoComplete="off"
                {...register('value')}
              />
              <FieldError
                errors={
                  formState.errors.value?.message
                    ? [{ message: t(formState.errors.value.message) }]
                    : undefined
                }
              />
            </Field>
            <Button
              type="submit"
              size="sm"
              className="justify-self-start sm:mt-7"
              disabled={setOverride.isPending || keyProblem !== null}
            >
              {setOverride.isPending
                ? t('overrideForm.saving')
                : t('overrideForm.save')}
            </Button>
          </FieldGroup>
          <EnvOverrideWarnings warnings={setOverride.data?.warnings} />
          {setOverride.isError ? (
            <Alert variant="destructive" className="mt-3">
              <AlertDescription>{setOverride.error.message}</AlertDescription>
            </Alert>
          ) : null}
        </form>
        <PreviewEnvExcludeRow appName={appName} keys={envKeys} />
        <ConfirmDialog
          open={removing !== null}
          onOpenChange={(next) => {
            if (!next) setRemoving(null)
          }}
          title={t('removeScoped.title', { key: removing })}
          description={t('removeScoped.previewBody', { key: removing })}
          confirmLabel={t('removeScoped.confirm')}
          tone="destructive"
          pending={clearOverride.isPending}
          error={clearOverride.isError ? clearOverride.error.message : null}
          onConfirm={() => {
            if (!removing) return
            clearOverride.mutate(removing, {
              onSuccess: () => {
                setRemoving(null)
              },
            })
          }}
        />
      </CardContent>
    </Card>
  )
}
