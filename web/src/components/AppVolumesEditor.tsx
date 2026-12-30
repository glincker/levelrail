import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { zodResolver } from '@hookform/resolvers/zod'
import { useForm } from 'react-hook-form'
import type { TFunction } from 'i18next'
import { z } from 'zod'
import {
  ServerGlassIcon,
  TrashGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { VolumeGauge } from './VolumeGauge'
import { DeclaredVolumeHint } from './DeclaredVolumeHint'
import { VolumeActions } from './VolumeActions'
import { VolumeLastBackup } from './VolumeLastBackup'
import { useVolumeUsage } from '../queries/volumeUsage'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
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
import {
  Field,
  FieldError,
  FieldGroup,
  FieldLabel,
} from '@/components/ui/field'
import { EmptyState } from '@/components/ui/empty-state'
import { Input } from '@/components/ui/input'
import { useSetAppVolumes } from '../queries/appVolumes'
import { useRestartRequiredToast } from '../hooks/useRestartRequiredToast'
import type { AppVolume } from '../types/appDetail'
import { showVolumesEditor } from '../lib/appTabState'
import { SaveEffect } from './SaveEffect'
import { isMountPath, suggestVolumeName } from '../lib/volumeSuggestion'

// Mirrors internal/api/apps_volumes_attach.go's own volumeNameRe: lowercase
// alphanumeric and hyphens, starting with a letter, the same convention
// internal/spec's nameLike enforces for an app.yaml-declared volume.
const volumeNameRe = /^[a-z][a-z0-9-]*$/

function newVolumeSchema(t: TFunction<'appFiles'>) {
  return z.object({
    name: z
      .string()
      .trim()
      .min(1, t('volumes.editor.nameRequired'))
      .regex(volumeNameRe, t('volumes.editor.nameFormat')),
    path: z
      .string()
      .trim()
      .min(2, t('volumes.editor.pathRequired'))
      .regex(/^\//, t('volumes.editor.pathAbsolute')),
  })
}

type NewVolumeFormValues = z.infer<ReturnType<typeof newVolumeSchema>>

// Detaching stops the container from mounting this path on its next
// restart, so a confirm step matters even though the volume itself
// (and its data) is untouched in Docker.
function DetachVolumeButton({
  volume,
  disabled,
  onConfirm,
}: {
  volume: AppVolume
  disabled: boolean
  onConfirm: () => void
}) {
  const [open, setOpen] = useState(false)
  const { t } = useTranslation('appFiles')
  return (
    <ModalShell
      open={open}
      onOpenChange={setOpen}
      size="sm"
      trigger={
        <DialogTrigger
          render={
            <Button
              type="button"
              variant="ghost"
              size="icon-sm"
              disabled={disabled}
              aria-label={t('volumes.editor.detachLabel', {
                name: volume.name,
              })}
            />
          }
        >
          <TrashGlassIcon
            className="size-5 text-muted-foreground"
            aria-hidden="true"
          />
        </DialogTrigger>
      }
      focusBody
    >
      <div className="grid gap-4">
        <ModalHeader>
          <DialogTitle className="flex items-center gap-1.5 text-destructive">
            <TriangleAlertGlassIcon
              className="size-6 text-tone-warning"
              aria-hidden="true"
            />
            {t('volumes.editor.detachTitle', { name: volume.name })}
          </DialogTitle>
          <DialogDescription>
            {t('volumes.editor.detachBody', { path: volume.container_path })}
          </DialogDescription>
        </ModalHeader>
        <ModalFooter>
          <Button
            type="button"
            variant="outline"
            onClick={() => setOpen(false)}
          >
            {t('volumes.editor.cancel')}
          </Button>
          <Button
            type="button"
            variant="destructive"
            onClick={() => {
              setOpen(false)
              onConfirm()
            }}
          >
            {t('volumes.editor.detach')}
          </Button>
        </ModalFooter>
      </div>
    </ModalShell>
  )
}

// Attach (or remove) a named Docker volume on this service outside a
// redeploy, via PUT /api/v1/apps/{name}/volumes (queries/appVolumes.ts).
// Previously the only way to declare a volume was hand-editing app.yaml
// and redeploying; this is the form-based counterpart EnvEditor already
// has for env vars, same full-replace-the-list shape as
// PreviewEnvOverridesEditor's own add/remove rows.
//
// A size field is deliberately omitted: Docker's local volume driver has
// no quota concept, so a "size" input here would be decorative, not
// enforced, and resize is not offered for the same reason (see
// internal/docker's volume helpers, which only ever report observed disk
// usage, never a settable limit).
export function AppVolumesEditor({
  appName,
  volumes,
  initialPath,
}: {
  appName: string
  volumes: AppVolume[] | undefined
  initialPath?: string
}) {
  const { t } = useTranslation('appFiles')
  const prefill =
    initialPath && isMountPath(initialPath) ? initialPath : undefined
  const [adding, setAdding] = useState(Boolean(prefill))
  const setVolumes = useSetAppVolumes(appName)
  const { data: usageList } = useVolumeUsage()
  const notifyRestartRequired = useRestartRequiredToast()
  const {
    register,
    handleSubmit,
    formState,
    reset,
    setError,
    setFocus,
    setValue,
  } = useForm<NewVolumeFormValues>({
    resolver: zodResolver(newVolumeSchema(t)),
    defaultValues: prefill
      ? {
          name: suggestVolumeName(
            prefill,
            (volumes ?? []).map((v) => v.name),
          ),
          path: prefill,
        }
      : { name: '', path: '' },
  })

  const current = volumes ?? []
  const editorShown = showVolumesEditor(current.length, adding)

  useEffect(() => {
    if (adding) setFocus('name')
  }, [adding, setFocus])

  const onSubmit = handleSubmit((values) => {
    const name = values.name.trim()
    const path = values.path.trim()
    if (current.some((v) => v.name === name)) {
      setError('name', {
        message: t('volumes.editor.nameTaken', { name }),
      })
      return
    }
    if (current.some((v) => v.container_path === path)) {
      setError('path', {
        message: t('volumes.editor.pathTaken', { path }),
      })
      return
    }
    setVolumes.mutate([...current, { name, container_path: path }], {
      onSuccess: () => {
        reset({ name: '', path: '' })
        notifyRestartRequired(appName, t('volumes.editor.attached', { name }))
      },
    })
  })

  const removeVolume = (name: string) => {
    setVolumes.mutate(
      current.filter((v) => v.name !== name),
      {
        onSuccess: () => {
          notifyRestartRequired(appName, t('volumes.editor.detached', { name }))
        },
      },
    )
  }

  const hint = (
    <DeclaredVolumeHint
      appName={appName}
      volumes={current}
      onPick={(name, path) => {
        setValue('name', name, { shouldDirty: true })
        setValue('path', path, { shouldDirty: true })
        setAdding(true)
      }}
    />
  )

  if (!editorShown) {
    return (
      <Card>
        <CardContent>
          {hint}
          <EmptyState
            compact
            icon={<ServerGlassIcon className="size-5" />}
            title={t('volumes.emptyTitle')}
            description={t('volumes.empty')}
            action={
              <Button
                type="button"
                size="sm"
                onClick={() => {
                  setAdding(true)
                }}
              >
                {t('volumes.add')}
              </Button>
            }
          />
        </CardContent>
      </Card>
    )
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <ServerGlassIcon className="size-5" aria-hidden="true" />
          {t('volumes.editor.title')}
        </CardTitle>
        <CardDescription>{t('volumes.editor.description')}</CardDescription>
      </CardHeader>
      <CardContent>
        {current.length > 0 ? (
          <ul className="mb-4 divide-y divide-border">
            {current.map((v) => (
              <li
                key={v.name}
                className="space-y-1 py-2 text-sm first:pt-0 last:pb-0"
              >
                <div className="flex items-center justify-between gap-2">
                  <span className="flex min-w-0 flex-wrap gap-x-2 font-mono break-all">
                    {v.name}
                    <span className="text-muted-foreground">
                      {v.container_path}
                    </span>
                  </span>
                  <DetachVolumeButton
                    volume={v}
                    disabled={setVolumes.isPending}
                    onConfirm={() => {
                      removeVolume(v.name)
                    }}
                  />
                </div>
                <VolumeGauge
                  name={v.name}
                  usage={
                    Array.isArray(usageList)
                      ? usageList.find(
                          (u) => u.app === appName && u.volume === v.name,
                        )
                      : undefined
                  }
                />
                <VolumeLastBackup app={appName} volume={v.name} />
                <VolumeActions app={appName} volume={v.name} />
              </li>
            ))}
          </ul>
        ) : null}
        {current.length > 0 ? (
          <p className="mb-4 text-xs text-muted-foreground">
            {t('volumes.actions.noLimit')}
          </p>
        ) : null}
        <div className="mb-3 empty:hidden">{hint}</div>
        <form
          onSubmit={(e) => {
            void onSubmit(e)
          }}
        >
          <FieldGroup className="grid gap-3 sm:grid-cols-[minmax(0,1fr)_minmax(0,1fr)_auto] sm:items-start">
            <Field>
              <FieldLabel htmlFor="new-volume-name">
                {t('volumes.editor.name')}
              </FieldLabel>
              <Input
                id="new-volume-name"
                className="font-mono"
                placeholder="data"
                autoComplete="off"
                autoCapitalize="off"
                spellCheck={false}
                {...register('name')}
              />
              <FieldError
                errors={
                  formState.errors.name ? [formState.errors.name] : undefined
                }
              />
            </Field>
            <Field>
              <FieldLabel htmlFor="new-volume-path">
                {t('volumes.editor.path')}
              </FieldLabel>
              <Input
                id="new-volume-path"
                className="font-mono"
                placeholder="/data"
                autoComplete="off"
                spellCheck={false}
                {...register('path')}
              />
              <FieldError
                errors={
                  formState.errors.path ? [formState.errors.path] : undefined
                }
              />
            </Field>
            <Button
              type="submit"
              size="sm"
              className="justify-self-start sm:mt-7"
              disabled={setVolumes.isPending}
            >
              {setVolumes.isPending
                ? t('volumes.editor.attaching')
                : t('volumes.editor.attach')}
            </Button>
          </FieldGroup>
          <SaveEffect setting="appVolumes" dirty={formState.isDirty} />
          {setVolumes.isError ? (
            <Alert variant="destructive" className="mt-3">
              <AlertDescription>{setVolumes.error.message}</AlertDescription>
            </Alert>
          ) : null}
        </form>
      </CardContent>
    </Card>
  )
}
