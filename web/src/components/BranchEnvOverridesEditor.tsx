import { zodResolver } from '@hookform/resolvers/zod'
import { useState } from 'react'
import { useForm, useWatch } from 'react-hook-form'
import { Trans, useTranslation } from 'react-i18next'
import { z } from 'zod'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import {
  GitBranchGlassIcon,
  LockGlassIcon,
  TrashGlassIcon,
} from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { Checkbox } from '@/components/ui/checkbox'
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
  useAppBranchEnvOverrides,
  useDeleteAppBranchEnvOverride,
  useSetAppBranchEnvOverride,
} from '../queries/appBranchEnv'
import { LoadError } from './LoadError'

const branchEnvOverrideSchema = z.object({
  branchPattern: z.string().trim().min(1, 'branchOverrides.patternRequired'),
  key: z.string().trim().min(1, 'overrideForm.keyRequired'),
  value: z.string().min(1, 'overrideForm.valueRequired'),
})

type BranchEnvOverrideFormValues = z.infer<typeof branchEnvOverrideSchema>

// Declares (or removes) one env var's value for a specific branch or
// branch pattern (an exact name, or a shell glob like "release/*"),
// applied on top of this app's own env, and on top of any unscoped
// "apps preview-env" override, only when a preview environment is
// created from a matching branch. Listed separately from EnvEditor and
// PreviewEnvOverridesEditor since these two only ever apply to a subset
// of previews, not every preview unconditionally. A secret-marked
// override's value is never returned by the server once saved, the
// same rule SecretsEditor already establishes for per-app secrets.
export function BranchEnvOverridesEditor({ appName }: { appName: string }) {
  const overridesQuery = useAppBranchEnvOverrides(appName)
  const setOverride = useSetAppBranchEnvOverride(appName)
  const deleteOverride = useDeleteAppBranchEnvOverride(appName)
  const [secret, setSecret] = useState(false)
  const { t } = useTranslation('envEditor')
  const [removing, setRemoving] = useState<{
    id: string
    key: string
    branch: string
  } | null>(null)
  const { register, handleSubmit, formState, reset, control } =
    useForm<BranchEnvOverrideFormValues>({
      resolver: zodResolver(branchEnvOverrideSchema),
      defaultValues: { branchPattern: '', key: '', value: '' },
    })

  const keyProblem = envKeyProblem(useWatch({ control, name: 'key' }).trim())

  const onSubmit = handleSubmit((values) => {
    if (keyProblem) return
    setOverride.mutate(
      {
        branchPattern: values.branchPattern.trim(),
        key: values.key.trim(),
        value: values.value,
        secret,
      },
      {
        onSuccess: () => {
          reset({ branchPattern: '', key: '', value: '' })
          setSecret(false)
          toast.add({ title: t('branchOverrides.saved'), type: 'success' })
        },
      },
    )
  })

  const overrides = overridesQuery.data ?? []

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <GitBranchGlassIcon className="size-5" />
          {t('branchOverrides.title')}
        </CardTitle>
        <CardDescription>
          <Trans
            t={t}
            i18nKey="branchOverrides.description"
            components={{ code: <code className="font-mono" /> }}
          />
        </CardDescription>
      </CardHeader>
      <CardContent>
        {!overridesQuery.data && overridesQuery.error ? (
          <LoadError
            error={overridesQuery.error}
            onRetry={() => void overridesQuery.refetch()}
          />
        ) : null}
        {overrides.length > 0 ? (
          <ul className="mb-4 space-y-1 rounded-md border border-border p-2">
            {overrides.map((o) => (
              <li
                key={o.id}
                className="flex items-center justify-between gap-2 rounded px-2 py-1 text-sm"
              >
                <span className="flex min-w-0 flex-wrap items-center gap-2 font-mono">
                  <Badge variant="outline">{o.branchPattern}</Badge>
                  <span>{o.key}</span>
                  {o.secret ? (
                    <span className="flex items-center gap-1 text-muted-foreground">
                      <LockGlassIcon className="size-5" />
                      {t('branchOverrides.hidden')}
                    </span>
                  ) : (
                    <span className="text-muted-foreground">{o.value}</span>
                  )}
                </span>
                <Button
                  type="button"
                  variant="ghost"
                  size="icon-sm"
                  disabled={deleteOverride.isPending}
                  onClick={() => {
                    deleteOverride.reset()
                    setRemoving({
                      id: o.id,
                      key: o.key,
                      branch: o.branchPattern,
                    })
                  }}
                  aria-label={t('branchOverrides.removeAria', {
                    key: o.key,
                    branch: o.branchPattern,
                  })}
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
          <FieldGroup className="grid gap-3 sm:grid-cols-3 sm:items-start">
            <Field>
              <FieldLabel htmlFor="branch-env-pattern">
                {t('branchOverrides.pattern')}
              </FieldLabel>
              <Input
                id="branch-env-pattern"
                className="font-mono"
                placeholder="release/*"
                autoComplete="off"
                autoCapitalize="off"
                spellCheck={false}
                {...register('branchPattern')}
              />
              <FieldError
                errors={
                  formState.errors.branchPattern?.message
                    ? [{ message: t(formState.errors.branchPattern.message) }]
                    : undefined
                }
              />
            </Field>
            <Field>
              <FieldLabel htmlFor="branch-env-key">
                {t('overrideForm.envVar')}
              </FieldLabel>
              <Input
                id="branch-env-key"
                className="font-mono"
                placeholder="FEATURE_FLAG"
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
              <FieldLabel htmlFor="branch-env-value">
                {t('overrideForm.value')}
              </FieldLabel>
              <Input
                id="branch-env-value"
                type={secret ? 'password' : 'text'}
                className="font-mono"
                placeholder={t('branchOverrides.valuePlaceholder')}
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
            <Field orientation="horizontal" className="sm:col-span-3">
              <Checkbox
                id="branch-env-secret"
                checked={secret}
                onCheckedChange={(checked) => {
                  setSecret(checked === true)
                }}
              />
              <FieldLabel htmlFor="branch-env-secret">
                {t('branchOverrides.secret')}
              </FieldLabel>
            </Field>
          </FieldGroup>
          <div className="mt-3">
            <Button
              type="submit"
              size="sm"
              disabled={setOverride.isPending || keyProblem !== null}
            >
              {setOverride.isPending
                ? t('overrideForm.saving')
                : t('overrideForm.save')}
            </Button>
          </div>
          <EnvOverrideWarnings warnings={setOverride.data?.warnings} />
          {setOverride.isError ? (
            <Alert variant="destructive" className="mt-3">
              <AlertDescription>{setOverride.error.message}</AlertDescription>
            </Alert>
          ) : null}
        </form>
        <ConfirmDialog
          open={removing !== null}
          onOpenChange={(next) => {
            if (!next) setRemoving(null)
          }}
          title={t('removeScoped.title', { key: removing?.key })}
          description={t('removeScoped.branchBody', {
            key: removing?.key,
            branch: removing?.branch,
          })}
          confirmLabel={t('removeScoped.confirm')}
          tone="destructive"
          pending={deleteOverride.isPending}
          error={deleteOverride.isError ? deleteOverride.error.message : null}
          onConfirm={() => {
            if (!removing) return
            deleteOverride.mutate(removing.id, {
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
