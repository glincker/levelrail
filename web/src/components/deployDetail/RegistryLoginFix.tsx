import { lazy, Suspense, useRef, useState, type ReactNode } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { KeyGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { useUntypedNamespaceT } from '../../i18n/untypedNamespaceT'
import { appDetailQueryOptions, useUpdateApp } from '../../queries/apps'
import { isPendingApproval, useTriggerDeploy } from '../../queries/deploys'
import { gitSourceQueryOptions } from '../../queries/gitSources'
import { useRegistryCredentialsOptional } from '../../queries/registryCredentials'
import { ApiError } from '../../lib/apiError'
import { imageRegistryHost } from '../../lib/registryLogin'
import type { AppDetail } from '../../types/appDetail'

const CreateRegistryCredentialDialog = lazy(() =>
  import('../CreateRegistryCredentialDialog').then((m) => ({
    default: m.CreateRegistryCredentialDialog,
  })),
)

// Failures a pull login can fix; an npm registry refusal or a push is not one.
const PULL_CODES = new Set([
  'registry_auth_failed',
  'image_pull_failed',
  'registry-auth',
  'registry_rate_limited',
])

function loginHost(stored: string): string {
  const bare = stored.replace(/^https?:\/\//, '').split('/')[0] ?? ''
  return imageRegistryHost(`${bare}/x`)
}

const withoutDigest = (ref: string) => ref.split('@')[0]

export interface RegistryLoginFixProps {
  appName: string
  // The image that failed; the fix is offered only while the app still runs it.
  image?: string
  code?: string
  rerunOf?: string
  /** Shown when a login cannot help, for example an app built from git. */
  fallback?: ReactNode
}

/** RegistryLoginFix saves or picks a login, attaches it to the app and redeploys. */
export function RegistryLoginFix(props: RegistryLoginFixProps) {
  if (!props.code || !PULL_CODES.has(props.code) || !props.appName) {
    return props.fallback ?? null
  }
  return <Fix {...props} />
}

function Fix({ appName, image, rerunOf, fallback }: RegistryLoginFixProps) {
  const t = useUntypedNamespaceT('connectSetup')
  const queryClient = useQueryClient()
  const { data: app } = useQuery(appDetailQueryOptions(appName))
  const git = useQuery(gitSourceQueryOptions(appName))
  const logins = useRegistryCredentialsOptional()
  const update = useUpdateApp(appName, { inlineError: true })
  const trigger = useTriggerDeploy(appName)
  const [adding, setAdding] = useState(false)
  const [busy, setBusy] = useState(false)
  const [status, setStatus] = useState('')
  // What the sentence said when the user clicked, checked again before writing.
  const shown = useRef<AppDetail | null>(null)

  const pulled = git.error instanceof ApiError && git.error.status === 404
  // Once a result is on screen it stays, even if the app moved to another image.
  const moved =
    !status && image && app && withoutDigest(image) !== withoutDigest(app.image)
  if (!app || !pulled || moved) {
    return fallback ?? null
  }
  const host = imageRegistryHost(app.image)
  const current = app.registry_credential ?? ''
  const saved = (logins.data ?? []).find(
    (c) => c.name !== current && loginHost(c.registry_host) === host,
  )

  const attach = async (name: string) => {
    const before = shown.current
    if (!before) return
    setBusy(true)
    setStatus(t('registryFix.working'))
    let attached = false
    try {
      const fresh = await queryClient.fetchQuery({
        ...appDetailQueryOptions(appName),
        staleTime: 0,
      })
      if (
        fresh.image !== before.image ||
        (fresh.registry_credential ?? '') !== (before.registry_credential ?? '')
      ) {
        setStatus(t('registryFix.changed'))
        return
      }
      await update.mutateAsync({ name: appName, registry_credential: name })
      attached = true
      const result = await trigger.mutateAsync({ image: fresh.image, rerunOf })
      setStatus(
        t(
          isPendingApproval(result)
            ? 'registryFix.approval'
            : 'registryFix.done',
          { name },
        ),
      )
    } catch (error) {
      setStatus(
        t(
          attached ? 'registryFix.redeployFailed' : 'registryFix.attachFailed',
          { name, error: error instanceof Error ? error.message : '' },
        ),
      )
    } finally {
      setBusy(false)
    }
  }

  return (
    <span className="flex basis-full flex-col items-start gap-2 text-xs">
      <span className="text-foreground">
        {t(current ? 'registryFix.hasLogin' : 'registryFix.noLogin', {
          image: app.image,
          host,
          login: current,
        })}
      </span>
      <span className="text-muted-foreground">
        {t('registryFix.plan', {
          app: appName,
          image: app.image,
          login: current || t('registryFix.none'),
        })}
      </span>
      <span className="flex flex-wrap items-center gap-2">
        {saved ? (
          <Button
            type="button"
            size="sm"
            disabled={busy}
            onClick={() => {
              shown.current = app
              void attach(saved.name)
            }}
          >
            <KeyGlassIcon size="1.4em" aria-hidden="true" />
            {t('registryFix.use', { name: saved.name })}
          </Button>
        ) : null}
        <Button
          type="button"
          size="sm"
          variant={saved ? 'outline' : 'default'}
          disabled={busy}
          onClick={() => {
            shown.current = app
            setStatus('')
            setAdding(true)
          }}
        >
          {t('registryFix.add')}
        </Button>
      </span>
      <span role="status" className="text-foreground">
        {status}
      </span>
      {adding ? (
        <Suspense fallback={null}>
          <CreateRegistryCredentialDialog
            initialHost={host}
            onDismiss={() => {
              setAdding(false)
            }}
            onCreated={(created) => {
              if (loginHost(created.registry_host) !== host) {
                setStatus(t('registryFix.wrongHost', { name: created.name }))
                return
              }
              void attach(created.name)
            }}
          />
        </Suspense>
      ) : null}
    </span>
  )
}

// ref: 29bb4839dd8f
