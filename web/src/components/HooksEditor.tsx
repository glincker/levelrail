import { zodResolver } from '@hookform/resolvers/zod'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { z } from 'zod'
import { TerminalGlassIcon } from '@thesvg/ui-react'
import type { AppDetail } from '../types/appDetail'
import { useUpdateApp } from '../queries/apps'
import { useAppHookRuns, type HookRun } from '../queries/appHookRuns'
import { useRestartRequiredToast } from '../hooks/useRestartRequiredToast'
import { useUnsavedGuard } from '../hooks/useUnsavedGuard'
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
import { Field, FieldDescription, FieldLabel } from '@/components/ui/field'
import { CodeBlock } from '@/components/ui/code-block'
import { Input } from '@/components/ui/input'
import { formatDateTime } from '@/lib/formatDate'
import { MigrationSafetyPanel } from './MigrationSafetyPanel'
import { SaveEffect } from './SaveEffect'

const hooksSchema = z.object({
  preDeploy: z.string().trim(),
  postDeploy: z.string().trim(),
})

type HooksFormValues = z.infer<typeof hooksSchema>

function toFieldValues(app: AppDetail): HooksFormValues {
  return {
    preDeploy: app.hooks?.pre_deploy ?? '',
    postDeploy: app.hooks?.post_deploy ?? '',
  }
}

// Same full-replace-PUT pattern as HealthCheckEditor/DeployStrategyEditor,
// bound to AppDetail.hooks instead. Saving is only staged, not live:
// hooks run when the reconciler creates a fresh container
// (internal/reconcile/application.Controller), so
// useRestartRequiredToast's "restart to apply" messaging applies here
// exactly the way it already does for HealthCheckEditor.
export function HooksEditor({ app }: { app: AppDetail }) {
  const { t } = useTranslation('deployHooks')
  const updateApp = useUpdateApp(app.name, { inlineError: true })
  const notifyRestartRequired = useRestartRequiredToast()
  const hasHooks = !!(app.hooks?.pre_deploy || app.hooks?.post_deploy)
  const { data: hookRuns } = useAppHookRuns(app.name, hasHooks)

  const { register, handleSubmit, formState, reset, getValues } =
    useForm<HooksFormValues>({
      resolver: zodResolver(hooksSchema),
      values: toFieldValues(app),
      resetOptions: { keepDirtyValues: true },
    })

  const guard = useUnsavedGuard(formState.isDirty)

  const onSubmit = handleSubmit((values) => {
    const preDeploy = values.preDeploy.trim()
    const postDeploy = values.postDeploy.trim()
    updateApp.mutate(
      {
        name: app.name,
        hooks:
          preDeploy || postDeploy
            ? {
                pre_deploy: preDeploy || undefined,
                post_deploy: postDeploy || undefined,
              }
            : null,
      },
      {
        onSuccess: () => {
          reset(getValues())
          notifyRestartRequired(app.name, t('saved'))
        },
      },
    )
  })

  return (
    <Card>
      {guard}
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <TerminalGlassIcon className="size-5" />
          {t('title')}
        </CardTitle>
        <CardDescription>{t('description')}</CardDescription>
      </CardHeader>
      <CardContent>
        <form
          onSubmit={(e) => {
            void onSubmit(e)
          }}
          className="space-y-4"
        >
          <Field data-invalid={formState.errors.preDeploy ? true : undefined}>
            <FieldLabel htmlFor="hooks-pre-deploy">{t('pre.label')}</FieldLabel>
            <Input
              id="hooks-pre-deploy"
              {...register('preDeploy')}
              className="font-mono"
              placeholder="rails db:migrate"
              aria-invalid={!!formState.errors.preDeploy}
            />
            <FieldDescription>{t('pre.help')}</FieldDescription>
            {hasHooks ? (
              <HookRunSummary
                label={t('pre.lastRun')}
                run={hookRuns?.pre_deploy}
              />
            ) : null}
          </Field>

          <Field data-invalid={formState.errors.postDeploy ? true : undefined}>
            <FieldLabel htmlFor="hooks-post-deploy">
              {t('post.label')}
            </FieldLabel>
            <Input
              id="hooks-post-deploy"
              {...register('postDeploy')}
              className="font-mono"
              placeholder="curl -f https://hooks.example.com/deployed"
              aria-invalid={!!formState.errors.postDeploy}
            />
            <FieldDescription>{t('post.help')}</FieldDescription>
            {hasHooks ? (
              <HookRunSummary
                label={t('post.lastRun')}
                run={hookRuns?.post_deploy}
              />
            ) : null}
          </Field>

          <SaveEffect setting="appHooks" dirty={formState.isDirty} />
          <div className="flex items-center gap-2">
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
        <MigrationSafetyPanel />
      </CardContent>
    </Card>
  )
}

function HookRunSummary({ label, run }: { label: string; run?: HookRun }) {
  const { t } = useTranslation('deployHooks')
  if (!run) {
    return (
      <p className="mt-1 text-xs text-muted-foreground">
        {t('neverRun', { label })}
      </p>
    )
  }
  return (
    <div className="mt-1 space-y-1">
      <p className="text-xs text-muted-foreground">
        {label}:{' '}
        <Badge variant={run.success ? 'success' : 'destructive'}>
          {run.success ? t('success') : t('failed', { code: run.exit_code })}
        </Badge>{' '}
        {t('ranAt', { time: formatDateTime(new Date(run.ran_at)) })}
      </p>
      {run.output ? (
        <CodeBlock code={run.output} maxHeight="sm" wrapToggle={false} />
      ) : null}
    </div>
  )
}
