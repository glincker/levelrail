import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { UploadGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { LoadError } from '@/components/LoadError'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { OptionSelect } from '@/components/ui/option-select'
import { RoleGate } from '@/components/ui/RoleGate'
import { toast } from '@/components/ui/toast'
import { ApiError } from '../../lib/apiError'
import { SettingsSection } from '../settingsKit/SettingsSection'
import { useAppListOptional } from '../../queries/apps'
import {
  useObjectStorageSettings,
  useSetObjectStorageEnabled,
} from '../../queries/objectStorage'
import {
  useAllStorageBuckets,
  useCreateStorageBucket,
} from '../../queries/storageBuckets'
import type { ObjectStorageSettings } from '../../types/storageBuckets'
import { BuiltinBucketRow } from './BuiltinBucketRow'

// App names never contain a space, so this cannot collide with one.
const NO_APP = 'no app'

function statusKey(s: ObjectStorageSettings) {
  if (!s.enabled) return 'builtin.statusOff'
  if (s.status === 'running') return 'builtin.statusRunning'
  return s.status === 'error' ? 'builtin.statusError' : 'builtin.statusStarting'
}

function freeName(taken: Set<string>): string {
  let name = 'files'
  for (let i = 2; taken.has(name); i++) name = `files-${i}`
  return name
}

function CreateForm({
  taken,
  appNames,
}: Readonly<{ taken: Set<string>; appNames: string[] }>) {
  const { t } = useTranslation('storageBuckets')
  const create = useCreateStorageBucket()
  const [typed, setTyped] = useState<string | null>(null)
  const [app, setApp] = useState('')
  const [prefix, setPrefix] = useState('S3')
  const name = typed ?? freeName(taken)

  function submit(event: FormEvent) {
    event.preventDefault()
    create.mutate(
      {
        name,
        target_id: 'builtin',
        ...(app ? { app_name: app, env_prefix: prefix } : {}),
      },
      {
        onSuccess: () => {
          setTyped(null)
          setApp('')
          toast.add({ title: t('create.created'), type: 'success' })
        },
        onError: (error) =>
          toast.add({
            title: t('create.failed'),
            description: error.message,
            type: 'error',
          }),
      },
    )
  }

  return (
    <form onSubmit={submit} className="flex flex-wrap items-end gap-2">
      <div className="space-y-1">
        <Label htmlFor="builtin-bucket-name">{t('builtin.bucketName')}</Label>
        <Input
          id="builtin-bucket-name"
          className="w-48"
          value={name}
          onChange={(e) => {
            setTyped(e.target.value)
          }}
        />
      </div>
      <div className="space-y-1">
        <Label htmlFor="builtin-bucket-app">{t('builtin.app')}</Label>
        <OptionSelect
          id="builtin-bucket-app"
          className="w-48"
          value={app || NO_APP}
          onChange={(next) => {
            setApp(next === NO_APP ? '' : next)
          }}
          options={[
            { value: NO_APP, label: t('builtin.noApp') },
            ...appNames.map((n) => ({ value: n, label: n })),
          ]}
        />
      </div>
      {app ? (
        <div className="space-y-1">
          <Label htmlFor="builtin-bucket-prefix">
            {t('builtin.envPrefix')}
          </Label>
          <Input
            id="builtin-bucket-prefix"
            className="w-24"
            value={prefix}
            onChange={(e) => {
              setPrefix(e.target.value.toUpperCase())
            }}
          />
        </div>
      ) : null}
      <RoleGate ability="write:sensitive">
        <Button type="submit" disabled={create.isPending || name.length < 2}>
          {t('builtin.create')}
        </Button>
      </RoleGate>
    </form>
  )
}

/** BuiltinStorageSection turns built-in object storage on and manages its buckets. */
export function BuiltinStorageSection() {
  const { t } = useTranslation('storageBuckets')
  const { t: ts } = useTranslation('settingsSections')
  const settings = useObjectStorageSettings()
  const toggle = useSetObjectStorageEnabled()
  const buckets = useAllStorageBuckets()
  const apps = useAppListOptional().data
  const [turningOff, setTurningOff] = useState(false)
  const data = settings.data
  const unavailable =
    settings.error instanceof ApiError && settings.error.status === 501
  const builtin = (buckets.data ?? []).filter((b) => b.builtin)
  const appNames = (apps ?? []).map((a) => a.name)

  function setEnabled(enabled: boolean) {
    toggle.mutate(enabled, {
      onSuccess: () => {
        setTurningOff(false)
        toast.add({ title: t('builtin.saved'), type: 'success' })
      },
      onError: (error) =>
        toast.add({
          title: t('builtin.saveFailed'),
          description: error.message,
          type: 'error',
        }),
    })
  }

  return (
    <SettingsSection
      id="builtin-storage"
      icon={<UploadGlassIcon size="1.4em" aria-hidden="true" />}
      title={t('builtin.title')}
      description={t('builtin.localOnly')}
      summary={data ? t(statusKey(data)) : t('builtin.beta')}
      keywords={ts('storagePage.sections.builtin.keywords')}
      modified={Boolean(data?.enabled)}
      persistentActions
      status={
        <>
          <Badge variant="outline">{t('builtin.beta')}</Badge>
          {data ? (
            <Badge
              role="status"
              variant={data.status === 'error' ? 'destructive' : 'outline'}
            >
              {t(statusKey(data))}
            </Badge>
          ) : null}
        </>
      }
      actions={
        data ? (
          <RoleGate ability="write:sensitive">
            <Button
              type="button"
              size="sm"
              variant={data.enabled ? 'outline' : 'default'}
              disabled={toggle.isPending}
              onClick={() => {
                if (data.enabled) setTurningOff(true)
                else setEnabled(true)
              }}
            >
              {data.enabled ? t('builtin.off') : t('builtin.on')}
            </Button>
          </RoleGate>
        ) : null
      }
    >
      <div className="space-y-3 p-4">
        {settings.isError ? (
          <Alert variant={unavailable ? 'default' : 'destructive'}>
            <AlertDescription className="flex flex-wrap items-center gap-3">
              {unavailable ? settings.error.message : t('builtin.loadFailed')}
              {unavailable ? null : (
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  onClick={() => void settings.refetch()}
                >
                  {t('builtin.retry')}
                </Button>
              )}
            </AlertDescription>
          </Alert>
        ) : null}
        {data?.enabled && data.status !== 'running' ? (
          <Alert variant={data.status === 'error' ? 'destructive' : 'default'}>
            <AlertTitle>{t('builtin.notReady')}</AlertTitle>
            <AlertDescription>
              {data.message || t('builtin.starting')}
            </AlertDescription>
          </Alert>
        ) : null}
        {buckets.isError && !buckets.data ? (
          <LoadError
            error={buckets.error}
            onRetry={() => void buckets.refetch()}
          />
        ) : null}
        {data?.enabled && buckets.data ? (
          <CreateForm
            taken={new Set(buckets.data.map((b) => b.name))}
            appNames={appNames}
          />
        ) : null}
      </div>
      {builtin.length > 0 ? (
        <ul className="divide-y divide-border">
          {builtin.map((b) => (
            <BuiltinBucketRow key={b.id} bucket={b} appNames={appNames} />
          ))}
        </ul>
      ) : data?.enabled && buckets.data ? (
        <p className="p-4 text-sm text-muted-foreground">
          {t('builtin.empty')}
        </p>
      ) : null}
      <ConfirmDialog
        open={turningOff}
        onOpenChange={setTurningOff}
        title={t('builtin.offTitle')}
        description={t('builtin.offDescription')}
        confirmLabel={t('builtin.off')}
        tone="destructive"
        pending={toggle.isPending}
        onConfirm={() => {
          setEnabled(false)
        }}
      />
    </SettingsSection>
  )
}

// ref: db16f6ee1da2
