import { lazy, Suspense, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from '@tanstack/react-router'
import {
  FolderGlassIcon,
  RefreshCwGlassIcon,
  TrashGlassIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Input } from '@/components/ui/input'
import { NativeSelect } from '@/components/ui/native-select'
import { RoleGate } from '@/components/ui/RoleGate'
import { toast } from '@/components/ui/toast'
import { useRotateBucketKey } from '../../queries/objectStorage'
import {
  useBindAppBucket,
  useStorageBuckets,
} from '../../queries/storageBuckets'
import type { StorageBucket } from '../../types/storageBuckets'
import { BucketStateBadge } from './BucketStateBadge'
import { DeleteBuiltinBucketDialog } from './DeleteBuiltinBucketDialog'

const BucketBrowserDialog = lazy(() =>
  import('./BucketBrowserDialog').then((m) => ({
    default: m.BucketBrowserDialog,
  })),
)

function BoundEnvKeys({ app, id }: Readonly<{ app: string; id: string }>) {
  const { t } = useTranslation('storageBuckets')
  const keys = useStorageBuckets(app).data?.find((b) => b.id === id)?.env_keys
  return (
    <p className="text-xs text-muted-foreground">
      <Link
        to="/apps/$name/integrations"
        params={{ name: app }}
        className="underline"
      >
        {t('builtin.envVars', { app })}
      </Link>{' '}
      {keys ? (
        <code className="font-mono break-all">{keys.join(', ')}</code>
      ) : null}
    </p>
  )
}

/** BuiltinBucketRow shows one built-in bucket with bind, rotate and delete. */
export function BuiltinBucketRow({
  bucket,
  appNames,
}: Readonly<{ bucket: StorageBucket; appNames: string[] }>) {
  const { t } = useTranslation('storageBuckets')
  const bind = useBindAppBucket()
  const rotate = useRotateBucketKey()
  const [app, setApp] = useState('')
  const [prefix, setPrefix] = useState('S3')
  const [rotating, setRotating] = useState(false)
  const [deleting, setDeleting] = useState(false)
  const [browsing, setBrowsing] = useState(false)
  const bound = new Set(bucket.apps.map((a) => a.app_name))
  const free = appNames.filter((n) => !bound.has(n))
  const busy = bucket.state === 'deleting'

  function doBind() {
    bind.mutate(
      { app, id: bucket.id, envPrefix: prefix },
      {
        onSuccess: () => {
          setApp('')
          toast.add({ title: t('card.bound'), type: 'success' })
        },
        onError: (error) =>
          toast.add({
            title: t('card.bindFailed'),
            description: error.message,
            type: 'error',
          }),
      },
    )
  }

  function doRotate() {
    rotate.mutate(bucket.id, {
      onSuccess: (res) => {
        setRotating(false)
        const apps = res.apps.map((a) => a.app_name).join(', ')
        // app_restarted is one flag for all bound apps; false means none restarted.
        const failed = apps !== '' && !res.app_restarted
        toast.add({
          title: t('builtin.rotated'),
          description: apps
            ? t(failed ? 'builtin.notRestarted' : 'builtin.restarted', { apps })
            : undefined,
          type: failed ? 'error' : 'success',
        })
      },
      onError: (error) =>
        toast.add({
          title: t('builtin.rotateFailed'),
          description: error.message,
          type: 'error',
        }),
    })
  }

  return (
    <li className="space-y-2 px-4 py-3">
      <div className="flex flex-wrap items-center gap-2">
        <span className="text-sm font-medium text-foreground">
          {bucket.name}
        </span>
        <BucketStateBadge bucket={bucket} />
        {bucket.state_reason ? (
          <span className="text-xs text-muted-foreground">
            {bucket.state_reason}
          </span>
        ) : null}
        <div className="ml-auto flex flex-wrap items-center gap-2">
          {free.length > 0 && !busy ? (
            <>
              <NativeSelect
                aria-label={t('builtin.bindApp', { name: bucket.name })}
                value={app}
                onChange={(e) => {
                  setApp(e.target.value)
                }}
              >
                <option value="">{t('builtin.choose')}</option>
                {free.map((n) => (
                  <option key={n} value={n}>
                    {n}
                  </option>
                ))}
              </NativeSelect>
              {app ? (
                <Input
                  className="w-24"
                  aria-label={t('builtin.envPrefix')}
                  value={prefix}
                  onChange={(e) => {
                    setPrefix(e.target.value.toUpperCase())
                  }}
                />
              ) : null}
              <RoleGate ability="write:sensitive">
                <Button
                  type="button"
                  size="sm"
                  disabled={!app || bind.isPending}
                  onClick={doBind}
                >
                  {t('builtin.bind')}
                </Button>
              </RoleGate>
            </>
          ) : null}
          <RoleGate ability="read:sensitive">
            <Button
              type="button"
              size="sm"
              variant="outline"
              disabled={busy}
              aria-label={t('builtin.openName', { name: bucket.name })}
              onClick={() => {
                setBrowsing(true)
              }}
            >
              <FolderGlassIcon className="size-4" aria-hidden="true" />
              {t('builtin.open')}
            </Button>
          </RoleGate>
          <RoleGate ability="write:sensitive">
            <Button
              type="button"
              size="sm"
              variant="outline"
              disabled={busy}
              onClick={() => {
                setRotating(true)
              }}
            >
              <RefreshCwGlassIcon className="size-4" aria-hidden="true" />
              {t('builtin.rotate')}
            </Button>
          </RoleGate>
          <RoleGate ability="write:sensitive">
            <Button
              type="button"
              size="sm"
              variant="outline"
              disabled={busy}
              aria-label={t('builtin.deleteName', { name: bucket.name })}
              onClick={() => {
                setDeleting(true)
              }}
            >
              <TrashGlassIcon className="size-4" aria-hidden="true" />
              {t('builtin.delete')}
            </Button>
          </RoleGate>
        </div>
      </div>
      {bucket.apps.map((a) => (
        <BoundEnvKeys key={a.app_name} app={a.app_name} id={bucket.id} />
      ))}
      <ConfirmDialog
        open={rotating}
        onOpenChange={setRotating}
        title={t('builtin.rotateTitle', { name: bucket.name })}
        description={t('builtin.rotateDescription')}
        consequences={bucket.apps.map((a) =>
          t('builtin.willRestart', { app: a.app_name }),
        )}
        confirmLabel={t('builtin.rotate')}
        pending={rotate.isPending}
        onConfirm={doRotate}
      />
      {browsing ? (
        <Suspense fallback={null}>
          <BucketBrowserDialog
            bucket={bucket}
            onClose={() => {
              setBrowsing(false)
            }}
          />
        </Suspense>
      ) : null}
      {deleting ? (
        <DeleteBuiltinBucketDialog
          bucket={bucket}
          onClose={() => {
            setDeleting(false)
          }}
        />
      ) : null}
    </li>
  )
}

// ref: 25d823b3eb6a
