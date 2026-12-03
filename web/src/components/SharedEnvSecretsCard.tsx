import { zodResolver } from '@hookform/resolvers/zod'
import { Suspense, lazy, useState } from 'react'
import { useForm } from 'react-hook-form'
import { LockGlassIcon, XGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { toast } from '@/components/ui/toast'
import { ApiError } from '../lib/apiError'
import { SecretsNotConfiguredError } from '../queries/secrets'
import {
  useDeleteSharedEnvSecret,
  useSetSharedEnvSecret,
  useSharedEnvAll,
  type SharedEnvScope,
} from '../queries/sharedEnv'
import {
  isSharedEnvInUse,
  usageCount,
  useSharedEnvUsage,
} from '../queries/sharedEnvUsage'
import { SharedEnvInUseDialog } from './env/SharedEnvInUseDialog'
import { SharedEnvUsedBy } from './env/SharedEnvUsedBy'
import {
  SecretAgeBadge,
  SecretKeyValueFields,
  SecretNotConfiguredCard,
} from './SecretKeyValueFields'
import {
  secretKeyValueSchema,
  type SecretKeyValueFormValues,
} from '@/lib/secretKeyValueSchema'

const SharedSecretRotation = lazy(() =>
  import('./env/SharedSecretRotation').then((m) => ({
    default: m.SharedSecretRotation,
  })),
)

const scopeLabel: Record<SharedEnvScope, string> = {
  project: 'project',
  organization: 'organization',
  environment: 'environment',
}

// Manages secret-marked shared env vars at a project/organization/
// environment scope: encrypted the same way an app's own SecretsEditor
// handles { secret: true } env vars (internal/secrets, reused unchanged
// via PUT/DELETE .../env/secrets/{key}), every app filed under this
// scope inherits the decrypted value automatically at deploy time with
// no action needed on the app's own side (internal/reconcile/
// application's resolveEnv, via internal/sharedenv.Resolver). A plain
// (non-secret) shared var has its own separate full-replace editor per
// scope (OrganizationEnvEditor, EnvironmentEnvEditor, and the project
// equivalent); this card is deliberately scoped to the secret case only,
// so a full-replace PUT to the plain .../env endpoint can never
// accidentally wipe a secret-marked row (see store.DB.
// Set{Project,Organization,Environment}EnvVars' own is_secret-scoped
// DELETE clause).
export function SharedEnvSecretsCard({
  scope,
  id,
  bare = false,
}: {
  scope: SharedEnvScope
  id: string
  bare?: boolean
}) {
  const [revealValue, setRevealValue] = useState(false)
  const [notConfigured, setNotConfigured] = useState(false)
  const allQuery = useSharedEnvAll(scope, id)
  const setSecret = useSetSharedEnvSecret(scope, id)
  const deleteSecret = useDeleteSharedEnvSecret(scope, id)
  const [inUseKey, setInUseKey] = useState<string | null>(null)
  const { register, handleSubmit, formState, reset } =
    useForm<SecretKeyValueFormValues>({
      resolver: zodResolver(secretKeyValueSchema),
      defaultValues: { key: '', value: '' },
    })

  const secretKeys = (allQuery.data ?? []).filter((v) => v.secret)
  const usageQuery = useSharedEnvUsage(scope, id, secretKeys.length > 0)

  const onSubmit = handleSubmit((values) => {
    setSecret.mutate(
      { key: values.key.trim(), value: values.value },
      {
        onSuccess: () => {
          reset({ key: '', value: '' })
          setRevealValue(false)
          toast.add({ title: 'Secret shared variable saved.', type: 'success' })
        },
        onError: (error) => {
          if (error instanceof SecretsNotConfiguredError) {
            setNotConfigured(true)
          }
        },
      },
    )
  })

  if (notConfigured) {
    return <SecretNotConfiguredCard title="Secret shared variables" />
  }

  const generalError =
    setSecret.isError && !(setSecret.error instanceof SecretsNotConfiguredError)
      ? setSecret.error.message
      : deleteSecret.isError && !isSharedEnvInUse(deleteSecret.error)
        ? (deleteSecret.error as ApiError).message
        : null

  return (
    <Card
      className={
        bare ? 'gap-0 bg-transparent py-0 shadow-none ring-0' : undefined
      }
    >
      {bare ? null : (
        <CardHeader>
          <CardTitle className="flex items-center gap-2">
            <LockGlassIcon className="size-5" />
            Secret shared variables
          </CardTitle>
          <CardDescription>
            Encrypted values shared with every app filed under this{' '}
            {scopeLabel[scope]}, resolved fresh at deploy time. There is no way
            to view a value once saved: this only writes a value, it never reads
            one back.
          </CardDescription>
        </CardHeader>
      )}
      <CardContent className={bare ? 'px-0' : undefined}>
        {secretKeys.length > 0 ? (
          <ul className="mb-4 space-y-1 rounded-md border border-border p-2">
            {secretKeys.map((k) => (
              <li
                key={k.key}
                className="flex flex-wrap items-center justify-between gap-2 rounded px-2 py-1 text-sm"
              >
                <span className="flex min-w-0 flex-1 flex-col gap-0.5">
                  <span className="font-mono">{k.key}</span>
                  <SecretAgeBadge updatedAt={k.updatedAt} stale={k.stale} />
                  <SharedEnvUsedBy
                    usage={usageQuery.data?.find((u) => u.key === k.key)}
                  />
                </span>
                {k.key.endsWith('_PREVIOUS') ? null : (
                  <Suspense fallback={null}>
                    <SharedSecretRotation
                      scope={scope}
                      id={id}
                      secretKey={k.key}
                    />
                  </Suspense>
                )}
                <Button
                  type="button"
                  variant="ghost"
                  size="icon-sm"
                  disabled={deleteSecret.isPending}
                  onClick={() => {
                    const u = usageQuery.data?.find((x) => x.key === k.key)
                    if (u && usageCount(u) > 0) {
                      setInUseKey(k.key)
                      return
                    }
                    deleteSecret.mutate(
                      { key: k.key },
                      {
                        onError: (error) => {
                          if (isSharedEnvInUse(error)) setInUseKey(k.key)
                        },
                      },
                    )
                  }}
                  aria-label={`Remove ${k.key}`}
                >
                  <XGlassIcon className="size-5" />
                </Button>
              </li>
            ))}
          </ul>
        ) : null}
        {inUseKey ? (
          <SharedEnvInUseDialog
            scope={scope}
            id={id}
            keys={[inUseKey]}
            isPending={deleteSecret.isPending}
            onCancel={() => {
              setInUseKey(null)
              deleteSecret.reset()
            }}
            onConfirm={() => {
              deleteSecret.mutate(
                { key: inUseKey, force: true },
                {
                  onSuccess: () => {
                    setInUseKey(null)
                  },
                },
              )
            }}
          />
        ) : null}
        <form
          onSubmit={(e) => {
            void onSubmit(e)
          }}
        >
          <SecretKeyValueFields
            inline={bare}
            idPrefix={`${scope}-${id}-shared-secret`}
            register={register}
            errors={formState.errors}
            revealValue={revealValue}
            onToggleReveal={() => {
              setRevealValue((v) => !v)
            }}
          />
          <div className="mt-3">
            <Button type="submit" size="sm" disabled={setSecret.isPending}>
              {setSecret.isPending ? 'Saving...' : 'Save secret variable'}
            </Button>
          </div>
          {generalError ? (
            <Alert variant="destructive" className="mt-3">
              <AlertDescription>{generalError}</AlertDescription>
            </Alert>
          ) : null}
        </form>
      </CardContent>
    </Card>
  )
}
