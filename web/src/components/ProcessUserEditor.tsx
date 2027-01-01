import { zodResolver } from '@hookform/resolvers/zod'
import { useForm, useWatch } from 'react-hook-form'
import { z } from 'zod'
import { UserGlassIcon } from '@thesvg/ui-react'
import { useTranslation } from 'react-i18next'
import { InfoTip } from '@/components/kit'
import type { AppDetail } from '../types/appDetail'
import { useUpdateApp } from '../queries/apps'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { FieldError } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { useRestartRequiredToast } from '../hooks/useRestartRequiredToast'
import { useUnsavedGuard } from '../hooks/useUnsavedGuard'
import { SaveEffect } from './SaveEffect'

function schema(absolutePath: string) {
  return z.object({
    user: z.string().trim(),
    workingDir: z
      .string()
      .trim()
      .refine((dir) => dir === '' || dir.startsWith('/'), absolutePath),
  })
}

type Values = z.infer<ReturnType<typeof schema>>

// A name or uid of root, with or without a group.
const runsAsRoot = (user: string) => /^(root|0+)(:|$)/.test(user.trim())

export function ProcessUserEditor({ app }: { app: AppDetail }) {
  const { t } = useTranslation('processUser')
  const updateApp = useUpdateApp(app.name, { inlineError: true })
  const notifyRestartRequired = useRestartRequiredToast()
  const { control, register, handleSubmit, formState, reset, getValues } =
    useForm<Values>({
      resolver: zodResolver(schema(t('absolutePath'))),
      values: { user: app.user ?? '', workingDir: app.working_dir ?? '' },
      resetOptions: { keepDirtyValues: true },
    })
  const unsavedGuard = useUnsavedGuard(formState.isDirty)
  const user = useWatch({ control, name: 'user' })

  const onSubmit = handleSubmit((values) => {
    const submitted = getValues()
    updateApp.mutate(
      // An empty string clears the override, so the image default applies.
      { name: app.name, user: values.user, working_dir: values.workingDir },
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
          <UserGlassIcon className="size-5" />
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
          <div className="space-y-1">
            <Label htmlFor="process-user">{t('user.title')}</Label>
            <Input
              id="process-user"
              {...register('user')}
              className="font-mono"
              spellCheck={false}
              placeholder={t('imageDefault')}
            />
            <p className="text-xs text-muted-foreground">{t('user.help')}</p>
            {runsAsRoot(user) ? (
              <Alert variant="destructive">
                <AlertDescription>{t('rootWarning')}</AlertDescription>
              </Alert>
            ) : null}
          </div>
          <div className="space-y-1">
            <Label htmlFor="process-working-dir">{t('workingDir.title')}</Label>
            <Input
              id="process-working-dir"
              {...register('workingDir')}
              className="font-mono"
              spellCheck={false}
              placeholder={t('imageDefault')}
            />
            <p className="text-xs text-muted-foreground">
              {t('workingDir.help')}
            </p>
            <FieldError errors={[formState.errors.workingDir]} />
          </div>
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

// ref: 8e357ec6751b
