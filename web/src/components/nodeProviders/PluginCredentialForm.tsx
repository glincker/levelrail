import {
  useEffect,
  useMemo,
  useRef,
  useState,
  type ChangeEvent,
  type FormEvent,
} from 'react'
import { ExternalLinkGlassIcon, LockGlassIcon } from '@thesvg/ui-react'
import { BrandIcon, isBrandIconName } from '@/components/BrandIcon'
import { nodeProviderBrand } from '@/lib/providerBrands'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import {
  Field,
  FieldDescription,
  FieldGroup,
  FieldLabel,
} from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { SecretInput } from '@/components/ui/secret-input'
import type {
  CredentialField,
  CredentialMode,
  ProviderCatalogEntry,
} from '@/lib/nodeProviders/catalog'
import { ModalFooter } from '@/components/ui/modal-shell'
import { ProviderModalHeader } from './ProviderModalHeader'
import {
  CredentialTestTimeoutError,
  useSetPluginProviderCredential,
  useTestPluginProviderCredential,
} from '@/queries/providerCatalog'
import { toast, toastAction } from '@/components/ui/toast'
import { providerDisplayName } from '@/lib/nodeProviders/displayName'
import { CredentialDraftRow } from './CredentialDraftRow'
import {
  draftStore,
  wireDraftSignOutWipe,
  type DraftChoice,
} from '@/lib/credentialDraft'
import { CredentialTestPanel } from './CredentialTestPanel'
import {
  fieldHint,
  outcomeOf,
  requiredFilled,
  trimValues,
  type TestOutcome,
} from './credentialChecks'

wireDraftSignOutWipe()

// Built from the plugin's declared fields; secrets stay masked and are wiped once saved.
export function PluginCredentialForm({
  provider,
  entry,
  fields,
  onSaved,
  onCancel,
  showHeader = true,
  savedTitle,
}: {
  provider: string
  entry?: ProviderCatalogEntry
  fields: CredentialField[]
  onSaved: () => void
  onCancel?: () => void
  /** False when the host dialog already shows the provider card in its aside. */
  showHeader?: boolean
  /** Replaces the default connected toast title, for rotate and update flows. */
  savedTitle?: string
}) {
  const { t } = useTranslation('extensions')
  const save = useSetPluginProviderCredential()
  const test = useTestPluginProviderCredential()
  const [outcome, setOutcome] = useState<TestOutcome | null>(null)
  const name = providerDisplayName({ id: provider, name: entry?.name })
  const brand = nodeProviderBrand(provider) || entry?.logo || ''
  const formId = `plugin-cred-form-${provider}`
  // A plugin that declares only fields has one implicit mode; the switch hides then.
  const implicit: CredentialMode = useMemo(
    () => ({
      id: 'default',
      label: '',
      summary: '',
      recommended: false,
      docsUrl: '',
      fields,
    }),
    [fields],
  )
  const modes = useMemo<CredentialMode[]>(
    () =>
      entry && entry.credentialModes.length > 0
        ? entry.credentialModes
        : [implicit],
    [entry, implicit],
  )
  const declared = !!entry && entry.credentialModes.length > 0
  const [modeId, setModeId] = useState(
    (modes.find((m) => m.recommended) ?? modes[0] ?? implicit).id,
  )
  const mode = modes.find((m) => m.id === modeId) ?? modes[0] ?? implicit
  const modeFields = declared ? mode.fields : fields
  const [values, setValues] = useState<Record<string, string>>({})
  const ready = requiredFilled(modeFields, values)
  const busy = save.isPending || test.isPending

  const draft = draftStore()
  const [choice, setChoiceState] = useState<DraftChoice>(() =>
    draft.getChoice(),
  )
  const [restored, setRestored] = useState<number | null>(null)
  const sensitive = useMemo(
    () =>
      new Set(
        modeFields
          .filter((f) => f.secret || /arn/i.test(f.name))
          .map((f) => f.name),
      ),
    [modeFields],
  )
  const modeKey = declared ? mode.id : 'default'
  // Restore once per provider and mode; the secret field stays masked by its input type.
  useEffect(() => {
    let live = true
    void draft.load(provider, modeKey).then((r) => {
      if (!live || !r) return
      setValues(r.values)
      setRestored(Math.max(1, Math.ceil((r.expires - Date.now()) / 60_000)))
    })
    return () => {
      live = false
    }
  }, [draft, provider, modeKey])
  useEffect(() => {
    if (choice === 'off') return
    const id = setTimeout(() => {
      void draft.save(provider, modeKey, choice, values, sensitive)
    }, 500)
    return () => clearTimeout(id)
  }, [draft, provider, modeKey, choice, values, sensitive])
  const clearDraft = () => {
    draft.clear(provider)
    setRestored(null)
  }

  const inflight = useRef<AbortController | null>(null)
  // Cancel a running test and drop its late answer (closing the modal, editing a value).
  const cancelTest = () => {
    inflight.current?.abort()
    inflight.current = null
    test.reset()
  }
  useEffect(
    () => () => {
      inflight.current?.abort()
    },
    [],
  )

  const runTest = () => {
    cancelTest()
    setOutcome(null)
    save.reset()
    const ctl = new AbortController()
    inflight.current = ctl
    test.mutate(
      {
        provider,
        values: trimValues(values),
        mode: declared ? mode.id : undefined,
        signal: ctl.signal,
      },
      { onSuccess: (r) => setOutcome(outcomeOf(r)) },
    )
  }

  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (!ready || busy) return
    setOutcome(null)
    test.reset()
    save.mutate(
      {
        provider,
        values: trimValues(values),
        mode: declared ? mode.id : undefined,
      },
      {
        onSuccess: () => {
          setValues({})
          clearDraft()
          save.reset()
          toast.add({
            title: savedTitle ?? t('cred.connected', { name }),
            type: 'success',
            actionProps: toastAction(t('cred.openHub'), () => {
              window.location.assign(
                `/hubs/provider/${encodeURIComponent(provider)}`,
              )
            }),
          })
          onSaved()
        },
      },
    )
  }

  const header = showHeader ? (
    <ProviderModalHeader providerId={provider} entry={entry} />
  ) : null
  if (modeFields.length === 0 && modes.length < 2)
    return (
      <>
        {header}
        <p className="text-sm text-muted-foreground">{t('cred.none')}</p>
      </>
    )

  return (
    <form id={formId} onSubmit={submit} className="space-y-4">
      {header}
      {modes.length >= 2 ? (
        <section className="mb-3 space-y-2">
          <div
            role="group"
            aria-label={t('cred.modeLabel')}
            className="inline-flex w-fit max-w-full flex-wrap gap-0.5 rounded-lg bg-foreground/6 p-0.5"
          >
            {modes.map((m) => (
              <Button
                key={m.id}
                type="button"
                size="sm"
                variant={m.id === mode.id ? 'default' : 'ghost'}
                aria-pressed={m.id === mode.id}
                className="max-sm:min-h-8"
                onClick={() => {
                  cancelTest()
                  setOutcome(null)
                  clearDraft()
                  setModeId(m.id)
                  setValues({})
                }}
              >
                {m.label}
                {m.recommended ? (
                  <span
                    className={
                      m.id === mode.id
                        ? 'rounded-full bg-primary-foreground/20 px-1.5 text-xs text-primary-foreground'
                        : 'rounded-full bg-(--glinr-accent-soft) px-1.5 text-xs text-(--glinr-accent-fg)'
                    }
                  >
                    {t('cred.recommended')}
                  </span>
                ) : null}
              </Button>
            ))}
          </div>
          {mode.summary ? (
            <p className="text-xs text-muted-foreground">{mode.summary}</p>
          ) : null}
          {mode.docsUrl ? (
            <a
              href={mode.docsUrl}
              target="_blank"
              rel="noopener noreferrer"
              className="inline-flex min-h-8 items-center gap-1.5 rounded-full border border-border bg-(--glinr-accent-soft) px-3 py-1 text-xs font-medium text-(--glinr-accent-fg) focus-visible:ring-2 focus-visible:ring-(--glinr-accent-ring) focus-visible:outline-none"
            >
              {isBrandIconName(brand) ? (
                <BrandIcon name={brand} className="size-4" />
              ) : null}
              {t('cred.modeDocs', { name: mode.label })}
              <ExternalLinkGlassIcon size="1.1em" aria-hidden="true" />
            </a>
          ) : null}
        </section>
      ) : null}
      <FieldGroup className="grid gap-3 sm:grid-cols-2">
        {modeFields.map((f, i) => {
          const id = `plugin-cred-${provider}-${f.name}`
          const common = {
            id,
            name: f.name,
            placeholder: f.placeholder,
            required: f.required,
            spellCheck: false,
            autoFocus: i === 0,
            autoComplete: f.secret ? 'new-password' : 'off',
            className: 'font-mono',
            value: values[f.name] ?? '',
            onChange: (e: ChangeEvent<HTMLInputElement>) => {
              setOutcome(null)
              cancelTest()
              setValues((v) => ({ ...v, [f.name]: e.target.value }))
            },
          }
          const hint = fieldHint(f, values[f.name] ?? '')
          return (
            <Field key={f.name} className="gap-1.5" required={f.required}>
              <FieldLabel htmlFor={id}>
                {f.label}
                {f.required ? (
                  <span aria-hidden="true" className="text-tone-danger">
                    *
                  </span>
                ) : (
                  <span className="text-xs font-normal text-muted-foreground">
                    {t('cred.optional')}
                  </span>
                )}
              </FieldLabel>
              {f.secret ? <SecretInput {...common} /> : <Input {...common} />}
              {hint ? (
                <FieldDescription className="text-tone-warning">
                  {t(`cred.hint.${hint}`)}
                </FieldDescription>
              ) : f.hint ? (
                <FieldDescription>{f.hint}</FieldDescription>
              ) : null}
            </Field>
          )
        })}
      </FieldGroup>
      <CredentialDraftRow
        choice={choice}
        restoredMinutes={restored}
        onClear={() => {
          clearDraft()
          setValues({})
        }}
        onChoice={(c) => {
          draft.setChoice(c)
          setChoiceState(c)
          if (c === 'off') setRestored(null)
        }}
      />
      <CredentialTestPanel
        pending={test.isPending}
        outcome={outcome}
        providerName={name}
        errorMessage={
          save.isError
            ? save.error.message
            : test.isError
              ? test.error instanceof CredentialTestTimeoutError
                ? t('cred.timeout')
                : test.error.message
              : ''
        }
        onRetry={test.isError ? runTest : undefined}
        onRecheck={runTest}
      />
      <ModalFooter
        status={
          <p className="flex min-w-0 items-center gap-1.5 text-xs text-muted-foreground">
            <LockGlassIcon aria-hidden="true" className="size-3.5 shrink-0" />
            {t('cred.note')}
          </p>
        }
      >
        {onCancel ? (
          <Button
            type="button"
            variant="ghost"
            onClick={() => {
              clearDraft()
              onCancel()
            }}
          >
            {t('cred.cancel')}
          </Button>
        ) : null}
        <Button
          type="button"
          variant="outline"
          disabled={!ready || busy}
          title={ready ? undefined : t('cred.fillRequired')}
          onClick={runTest}
        >
          {test.isPending ? t('cred.testing') : t('cred.test')}
        </Button>
        <Button
          type="submit"
          form={formId}
          disabled={!ready || busy}
          title={ready ? undefined : t('cred.fillRequired')}
          aria-busy={save.isPending}
        >
          {save.isPending ? t('cred.saving') : t('cred.save')}
        </Button>
      </ModalFooter>
      {ready ? null : (
        <p className="sr-only" role="status">
          {t('cred.fillRequired')}
        </p>
      )}
    </form>
  )
}

// ref: beb70457e6c6
