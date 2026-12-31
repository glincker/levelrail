import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { LinkGlassIcon } from '@thesvg/ui-react'
import { ApiErrorAlert } from '../ApiErrorAlert'
import { NewAppPreflight } from '../PreflightPanel'
import { Banner } from '@/components/ui/banner'
import { Button } from '@/components/ui/button'
import { Field, FieldError, FieldHint, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { toast } from '@/components/ui/toast'
import { defaultCreateProject } from '../../lib/createProject'
import {
  resolveSubmittedProjectId,
  useOpenCreatedApp,
} from '../../lib/createResourcePlacement'
import { useCreateApp } from '../../queries/apps'
import { useNameFree } from '../../hooks/useNameFree'
import { usePortFromImage } from '../../hooks/usePortFromImage'
import { healthCheckFrom } from '../../lib/healthCheckDefaults'
import {
  isValidAppName,
  isValidHealthPath,
  isValidImageRef,
  isValidPort,
  type DeployLinkPrefill,
} from '../../lib/deployLink'

/** Notice shown above any form filled from a link, naming the source host. */
export function DeployLinkNotice({ prefill }: { prefill: DeployLinkPrefill }) {
  const { t } = useTranslation('newApp')
  return (
    <div className="space-y-3">
      <Banner
        variant="info"
        icon={<LinkGlassIcon size="1.4em" />}
        title={t('deployLink.title')}
      >
        {prefill.sourceHost
          ? t('deployLink.fromSource', { host: prefill.sourceHost })
          : t('deployLink.fromUnknown')}
      </Banner>
      {prefill.ignored.length > 0 ? (
        <Banner variant="warning" title={t('deployLink.ignoredTitle')}>
          {t('deployLink.ignoredBody', { params: prefill.ignored.join(', ') })}
        </Banner>
      ) : null}
    </div>
  )
}

/**
 * Create-app form prefilled from a deploy link. It never submits on its own,
 * and env values are always typed here, never read from the link.
 */
export function DeployLinkForm({ prefill }: { prefill: DeployLinkPrefill }) {
  const { t } = useTranslation('newApp')
  const openCreatedApp = useOpenCreatedApp()
  const createApp = useCreateApp()
  const [name, setName] = useState(prefill.name ?? '')
  const [image, setImage] = useState(prefill.image ?? '')
  const [port, setPort] = useState(
    prefill.port !== undefined ? String(prefill.port) : '',
  )
  const [health, setHealth] = useState(prefill.health ?? '')
  const [secrets, setSecrets] = useState<Record<string, string>>({})
  const [touched, setTouched] = useState(false)
  const imagePort = usePortFromImage({ image, port, setPort })
  const taken =
    useNameFree('app', name, isValidAppName(name.trim())) === false
      ? t('fields.nameTaken', { name: name.trim() })
      : null

  function lookUpPort(ref: string) {
    if (isValidImageRef(ref.trim())) imagePort.lookUp(ref)
  }

  // The link's image is never typed, so nothing would blur to look it up.
  useEffect(() => {
    lookUpPort(prefill.image ?? '')
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [prefill.image])

  const errors = {
    name: isValidAppName(name.trim()) ? null : t('deployLink.errors.name'),
    image: isValidImageRef(image.trim()) ? null : t('deployLink.errors.image'),
    port: isValidPort(port.trim()) ? null : t('deployLink.errors.port'),
    health:
      health.trim() === '' || isValidHealthPath(health.trim())
        ? null
        : t('deployLink.errors.health'),
  }
  const invalid = Object.values(errors).some((e) => e !== null)

  function submit(e: React.FormEvent) {
    e.preventDefault()
    setTouched(true)
    if (invalid || taken) return
    const filled = prefill.env.filter((k) => (secrets[k] ?? '') !== '')
    createApp.mutate(
      {
        name: name.trim(),
        image: image.trim(),
        port: Number(port.trim()),
        health: healthCheckFrom(health.trim() !== '', health),
        project_id: resolveSubmittedProjectId(defaultCreateProject()),
        ...(filled.length > 0
          ? {
              secret_env: filled,
              secrets: Object.fromEntries(
                filled.map((k) => [k, secrets[k] ?? '']),
              ),
            }
          : {}),
      },
      {
        onSuccess: (created) => {
          // useCreateApp already shows the address toast; do not bury it.
          if (!created.auto_domain) {
            toast.add({
              title: t('toast.created', { name: created.name }),
              type: 'success',
            })
          }
          openCreatedApp(created.name, created.deploy_attempt_id)
        },
      },
    )
  }

  return (
    <form onSubmit={submit} className="mx-auto w-full max-w-3xl space-y-5">
      <DeployLinkNotice prefill={prefill} />
      <div className="space-y-4">
        <Field>
          <FieldLabel htmlFor="dl-name">{t('deployLink.name')}</FieldLabel>
          <Input
            id="dl-name"
            value={name}
            onChange={(e) => {
              setName(e.target.value)
            }}
          />
          {touched && errors.name ? (
            <FieldError>{errors.name}</FieldError>
          ) : taken ? (
            <FieldError id="dl-name-taken">{taken}</FieldError>
          ) : null}
        </Field>
        <Field>
          <FieldLabel htmlFor="dl-image">{t('deployLink.image')}</FieldLabel>
          <Input
            id="dl-image"
            className="font-mono"
            value={image}
            onChange={(e) => {
              setImage(e.target.value)
            }}
            onBlur={() => {
              lookUpPort(image)
            }}
          />
          {touched ? <FieldError>{errors.image}</FieldError> : null}
        </Field>
        <Field>
          <FieldLabel htmlFor="dl-port">{t('deployLink.port')}</FieldLabel>
          <Input
            id="dl-port"
            type="number"
            min="1"
            max="65535"
            value={port}
            onChange={(e) => {
              imagePort.onPortEdit()
              setPort(e.target.value)
            }}
          />
          <FieldHint>{t('deployLink.portHint')}</FieldHint>
          {imagePort.exposed ? (
            <FieldHint>
              {t(
                imagePort.mismatch
                  ? 'fields.portNotExposed'
                  : 'fields.portFromImage',
                { ports: imagePort.exposed, port },
              )}
            </FieldHint>
          ) : null}
          {imagePort.mismatch ? (
            <Button
              type="button"
              variant="outline"
              size="sm"
              className="self-start"
              onClick={imagePort.useFirst}
            >
              {t('fields.useImagePort', { port: imagePort.first })}
            </Button>
          ) : null}
          {touched ? <FieldError>{errors.port}</FieldError> : null}
        </Field>
        <Field>
          <FieldLabel htmlFor="dl-health">{t('deployLink.health')}</FieldLabel>
          <Input
            id="dl-health"
            className="font-mono"
            placeholder="/healthz"
            value={health}
            onChange={(e) => {
              setHealth(e.target.value)
            }}
          />
          <FieldHint>{t('deployLink.healthHint')}</FieldHint>
          {touched ? <FieldError>{errors.health}</FieldError> : null}
        </Field>
      </div>

      {prefill.env.length > 0 ? (
        <div className="space-y-3">
          <h2 className="text-(length:--glinr-type-size-section) leading-(--glinr-type-leading-section) font-(weight:--glinr-type-heading-weight)">
            {t('deployLink.envTitle')}
          </h2>
          <p className="text-sm text-muted-foreground">
            {t('deployLink.envHint')}
          </p>
          {prefill.env.map((key) => (
            <Field key={key}>
              <FieldLabel htmlFor={`dl-env-${key}`} className="font-mono">
                {key}
              </FieldLabel>
              <Input
                id={`dl-env-${key}`}
                type="password"
                autoComplete="off"
                aria-label={t('deployLink.envValue', { key })}
                value={secrets[key] ?? ''}
                onChange={(e) => {
                  setSecrets((prev) => ({ ...prev, [key]: e.target.value }))
                }}
              />
            </Field>
          ))}
        </div>
      ) : null}

      <NewAppPreflight
        request={{
          name: name.trim() || undefined,
          image: image.trim() || undefined,
          port: Number(port.trim()) || undefined,
          env_keys: prefill.env.filter((k) => (secrets[k] ?? '') !== ''),
        }}
      />

      {createApp.isError ? <ApiErrorAlert error={createApp.error} /> : null}

      <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
        <Button
          type="submit"
          disabled={createApp.isPending || taken !== null}
          aria-describedby={taken ? 'dl-blocked' : undefined}
        >
          {createApp.isPending
            ? t('deployLink.deploying')
            : t('deployLink.deploy')}
        </Button>
        {taken ? (
          <p id="dl-blocked" className="text-sm text-muted-foreground">
            {t('deployLink.blockedName')}
          </p>
        ) : null}
      </div>
    </form>
  )
}
