import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { zodResolver } from '@hookform/resolvers/zod'
import { Suspense, lazy, useState } from 'react'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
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
import { Input } from '@/components/ui/input'
import { useUntypedNamespaceT } from '../i18n/untypedNamespaceT'
import { useUnsavedGuard } from '../hooks/useUnsavedGuard'
import { useSharedEnvRestartOffers } from './env/useSharedEnvRestartOffers'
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
import { LoadError } from './LoadError'

const SharedSecretRotation = lazy(() =>
  import('./env/SharedSecretRotation').then((m) => ({
    default: m.SharedSecretRotation,
  })),
)

// A name filter only helps once the list no longer fits on a screen.
const FILTER_AFTER = 8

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
export function SharedEnvSecretsCard(props: CardProps) {
  // A typed value or restart offer belongs to one scope only.
  return <ScopedCard key={`${props.scope}:${props.id}`} {...props} />
}

interface CardProps {
  scope: SharedEnvScope
  id: string
  bare?: boolean
}

function ScopedCard({ scope, id, bare = false }: CardProps) {
  const { offerRestart, offers } = useSharedEnvRestartOffers(scope, id)
  const tEnv = useUntypedNamespaceT('envEditor')
  const [filter, setFilter] = useState('')
  const [revealValue, setRevealValue] = useState(false)
  const [notConfigured, setNotConfigured] = useState(false)
  const allQuery = useSharedEnvAll(scope, id)
  const setSecret = useSetSharedEnvSecret(scope, id)
  const deleteSecret = useDeleteSharedEnvSecret(scope, id)
  const [inUseKey, setInUseKey] = useState<string | null>(null)
  const [confirmKey, setConfirmKey] = useState<string | null>(null)
  const { t } = useTranslation('environments')
  const { register, handleSubmit, formState, reset } =
    useForm<SecretKeyValueFormValues>({
      resolver: zodResolver(secretKeyValueSchema),
      defaultValues: { key: '', value: '' },
    })

  const secretKeys = (allQuery.data ?? []).filter((v) => v.secret)
  const usageQuery = useSharedEnvUsage(scope, id, secretKeys.length > 0)
  const unsavedGuard = useUnsavedGuard(formState.isDirty)
  const canFilter = secretKeys.length > FILTER_AFTER
  const needle = canFilter ? filter.trim().toLowerCase() : ''
  const shownKeys = secretKeys.filter((k) =>
    k.key.toLowerCase().includes(needle),
  )

  // A removed key has no usage afterwards, so its apps come from before.
  function offerAfterRemoval(key: string) {
    void offerRestart({ changed: [key], removed: [key] }, usageQuery.data)
  }

  const onSubmit = handleSubmit((values) => {
    setSecret.mutate(
      { key: values.key.trim(), value: values.value },
      {
        onSuccess: () => {
          void offerRestart({ changed: [values.key.trim()], removed: [] }, [])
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
      {unsavedGuard}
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
        {!allQuery.data && allQuery.error ? (
          <div className="mb-4">
            <LoadError
              error={allQuery.error}
              onRetry={() => void allQuery.refetch()}
            />
          </div>
        ) : null}
        {canFilter ? (
          <Input
            type="search"
            value={filter}
            onChange={(e) => setFilter(e.target.value)}
            aria-label={tEnv('filter.label')}
            placeholder={tEnv('filter.label')}
            className="mb-2 h-8 w-48 font-mono max-sm:h-10 max-sm:w-full"
          />
        ) : null}
        {needle && shownKeys.length === 0 ? (
          <p role="status" className="mb-4 text-sm text-muted-foreground">
            {tEnv('filter.none', { query: filter.trim() })}
          </p>
        ) : null}
        {shownKeys.length > 0 ? (
          <ul className="mb-4 space-y-1 rounded-md border border-border p-2">
            {shownKeys.map((k) => (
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
                    setConfirmKey(k.key)
                  }}
                  aria-label={`Remove ${k.key}`}
                >
                  <XGlassIcon className="size-5" />
                </Button>
              </li>
            ))}
          </ul>
        ) : null}
        <ConfirmDialog
          open={confirmKey !== null}
          onOpenChange={(open) => {
            if (!open) setConfirmKey(null)
          }}
          title={t('sharedSecretRemove.title', { key: confirmKey })}
          description={t('sharedSecretRemove.body')}
          confirmLabel={t('sharedSecretRemove.confirm')}
          tone="destructive"
          pending={deleteSecret.isPending}
          onConfirm={() => {
            if (confirmKey === null) return
            const key = confirmKey
            deleteSecret.mutate(
              { key },
              {
                onSuccess: () => {
                  setConfirmKey(null)
                  offerAfterRemoval(key)
                },
                onError: (error) => {
                  setConfirmKey(null)
                  if (isSharedEnvInUse(error)) setInUseKey(key)
                },
              },
            )
          }}
        />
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
                    offerAfterRemoval(inUseKey)
                  },
                },
              )
            }}
          />
        ) : null}
        <div className="mb-3 space-y-2 empty:hidden">{offers}</div>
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
