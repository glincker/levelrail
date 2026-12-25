import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ExternalLinkGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Field, FieldDescription, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { ModalShell } from '@/components/ui/modal-shell'
import { NativeSelect } from '@/components/ui/native-select'
import { Switch } from '@/components/ui/switch'
import { toast } from '@/components/ui/toast'
import { useConnectTracking } from '../../queries/trackingServers'
import type {
  TrackingProvider,
  TrackingSuggestion,
} from '../../types/trackingServers'

/** ConnectTrackingDialog signs in to one error tracking or analytics server. */
export function ConnectTrackingDialog({
  providers,
  suggestion,
  onClose,
}: {
  providers: TrackingProvider[]
  /** A server that already runs here, to prefill the form. */
  suggestion?: TrackingSuggestion
  onClose: () => void
}) {
  const { t } = useTranslation('errorTracking')
  const id = useId()
  const connect = useConnectTracking()
  const [providerKey, setProviderKey] = useState(
    suggestion?.provider ?? providers[0]?.key ?? '',
  )
  const [url, setUrl] = useState(suggestion?.base_url ?? '')
  const [apiKey, setApiKey] = useState('')
  const [org, setOrg] = useState('')
  const [team, setTeam] = useState('')
  const [name, setName] = useState('')
  const [shared, setShared] = useState(false)
  const provider = providers.find((p) => p.key === providerKey)
  const usesOrg = provider?.errors ?? false
  const urlNeeded = !provider?.default_base_url
  const ready =
    provider !== undefined &&
    apiKey.trim() !== '' &&
    (!urlNeeded || url.trim() !== '')

  function submit() {
    if (!ready) return
    connect.mutate(
      {
        provider: providerKey,
        base_url: url.trim(),
        api_key: apiKey.trim(),
        org: usesOrg ? org.trim() : '',
        team: usesOrg ? team.trim() : '',
        name: name.trim(),
        shared,
      },
      {
        onSuccess: (c) => {
          toast.add({
            title: t('connect.done', { name: c.name }),
            type: 'success',
          })
          onClose()
        },
      },
    )
  }

  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
      size="md"
      title={t('connect.title')}
      subtitle={t('connect.subtitle')}
      keepOpenOnOutsidePress
      focusBody
      footerStatus={t('connect.sealed')}
      footer={
        <Button
          type="submit"
          form={`${id}-form`}
          disabled={!ready || connect.isPending}
        >
          {connect.isPending ? t('connect.checking') : t('connect.submit')}
        </Button>
      }
    >
      <form
        id={`${id}-form`}
        className="grid gap-4 sm:grid-cols-2"
        onSubmit={(e) => {
          e.preventDefault()
          submit()
        }}
      >
        <Field>
          <FieldLabel htmlFor={`${id}-provider`}>
            {t('connect.provider')}
          </FieldLabel>
          <NativeSelect
            id={`${id}-provider`}
            value={providerKey}
            onChange={(e) => {
              setProviderKey(e.target.value)
              setUrl('')
            }}
          >
            {providers.map((p) => (
              <option key={p.key} value={p.key}>
                {p.beta ? t('connect.beta', { name: p.name }) : p.name}
              </option>
            ))}
          </NativeSelect>
        </Field>
        <Field>
          <FieldLabel htmlFor={`${id}-url`}>{t('connect.url')}</FieldLabel>
          <Input
            id={`${id}-url`}
            type="url"
            value={url}
            required={urlNeeded}
            placeholder={
              provider?.default_base_url ?? 'https://grafana.example.com'
            }
            onChange={(e) => {
              setUrl(e.target.value)
            }}
          />
        </Field>
        <Field className="sm:col-span-2">
          <FieldLabel htmlFor={`${id}-key`}>{t('connect.key')}</FieldLabel>
          <Input
            id={`${id}-key`}
            type="password"
            autoComplete="off"
            value={apiKey}
            required
            onChange={(e) => {
              setApiKey(e.target.value)
            }}
          />
          {provider ? (
            <FieldDescription>
              {t('connect.scopes', { scopes: provider.scopes })}{' '}
              <a
                href={provider.key_url}
                target="_blank"
                rel="noreferrer noopener"
                className="inline-flex items-center gap-1 text-primary underline underline-offset-4"
              >
                {t('connect.where')}
                <ExternalLinkGlassIcon
                  className="size-3.5"
                  aria-hidden="true"
                />
              </a>
            </FieldDescription>
          ) : null}
        </Field>
        {usesOrg ? (
          <>
            <Field>
              <FieldLabel htmlFor={`${id}-org`}>{t('connect.org')}</FieldLabel>
              <Input
                id={`${id}-org`}
                value={org}
                onChange={(e) => {
                  setOrg(e.target.value)
                }}
              />
              <FieldDescription>{t('connect.orgHint')}</FieldDescription>
            </Field>
            <Field>
              <FieldLabel htmlFor={`${id}-team`}>
                {t('connect.team')}
              </FieldLabel>
              <Input
                id={`${id}-team`}
                value={team}
                onChange={(e) => {
                  setTeam(e.target.value)
                }}
              />
              <FieldDescription>{t('connect.teamHint')}</FieldDescription>
            </Field>
          </>
        ) : null}
        <Field>
          <FieldLabel htmlFor={`${id}-name`}>{t('connect.name')}</FieldLabel>
          <Input
            id={`${id}-name`}
            value={name}
            placeholder={providerKey}
            onChange={(e) => {
              setName(e.target.value)
            }}
          />
        </Field>
        <Field>
          <FieldLabel htmlFor={`${id}-shared`}>
            {t('connect.shared')}
          </FieldLabel>
          <Switch
            id={`${id}-shared`}
            checked={shared}
            onCheckedChange={setShared}
          />
          <FieldDescription>{t('connect.sharedHint')}</FieldDescription>
        </Field>
        {connect.isError ? (
          <Alert variant="destructive" className="sm:col-span-2">
            <AlertDescription>{connect.error.message}</AlertDescription>
          </Alert>
        ) : null}
      </form>
    </ModalShell>
  )
}

// ref: 38503ce8c959
