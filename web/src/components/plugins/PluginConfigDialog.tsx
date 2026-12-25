import { useId, useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { Textarea } from '@/components/ui/textarea'
import { toast } from '@/components/ui/toast'
import {
  PluginHostsError,
  usePluginConfig,
  useSavePluginConfig,
  type PluginConfig,
  type PluginConfigField,
} from '../../queries/pluginConfig'

// null removes a saved hidden value.
type Value = string | boolean | null
type Values = Record<string, Value>

function shown(value: unknown): string {
  if (value === undefined || value === null) return ''
  return typeof value === 'string' ? value : JSON.stringify(value)
}

function initialValues(data: PluginConfig): Values {
  return Object.fromEntries(
    data.schema.map((f) => {
      // A hidden value shows as an empty input; leaving it keeps the stored one.
      const value = data.secret_set.includes(f.name)
        ? undefined
        : data.config[f.name]
      return [f.name, f.type === 'boolean' ? value === true : shown(value)]
    }),
  )
}

// Keys the schema does not list are kept, and an empty secret is left out so the server keeps it.
function fromForm(data: PluginConfig, values: Values): Record<string, unknown> {
  const next: Record<string, unknown> = { ...data.config }
  for (const f of data.schema) {
    const value = values[f.name]
    if (value === null) {
      next[f.name] = null
    } else if (typeof value === 'boolean') {
      if (value || f.name in data.config) next[f.name] = value
    } else if (value === undefined || value === '') {
      if (!data.secret_set.includes(f.name)) delete next[f.name]
    } else if (f.type === 'number' || f.type === 'integer') {
      next[f.name] = Number(value)
    } else {
      next[f.name] = value
    }
  }
  return next
}

// JSON numbers past the safe range, or a text that is no number, would be saved as something else.
function hasInexactNumber(value: unknown): boolean {
  if (typeof value === 'number') {
    return (
      !Number.isFinite(value) ||
      (Number.isInteger(value) && !Number.isSafeInteger(value))
    )
  }
  return (
    typeof value === 'object' &&
    value !== null &&
    Object.values(value).some(hasInexactNumber)
  )
}

function parseObject(text: string): Record<string, unknown> | null {
  try {
    const parsed: unknown = JSON.parse(text)
    return parsed && typeof parsed === 'object' && !Array.isArray(parsed)
      ? (parsed as Record<string, unknown>)
      : null
  } catch {
    return null
  }
}

function Field({
  field,
  value,
  previous,
  isSet,
  onChange,
}: Readonly<{
  field: PluginConfigField
  value: Value
  previous: Value
  isSet: boolean
  onChange: (v: Value) => void
}>) {
  const { t } = useTranslation('pluginConfig')
  const id = useId()
  const kept = isSet && value !== null
  const label = (
    <label id={`${id}-name`} htmlFor={id} className="font-medium break-all">
      {field.name}
      {field.required ? (
        <span className="font-normal text-muted-foreground">
          {' '}
          {t('required')}
        </span>
      ) : null}
    </label>
  )
  return (
    <div className="grid gap-1">
      {label}
      {field.type === 'boolean' ? (
        <input
          id={id}
          type="checkbox"
          className="size-4 justify-self-start"
          checked={value === true}
          onChange={(e) => onChange(e.target.checked)}
        />
      ) : field.type === 'enum' ? (
        <select
          id={id}
          className="h-9 rounded-md border bg-background px-2"
          value={String(value ?? '')}
          onChange={(e) => onChange(e.target.value)}
        >
          <option value="">{t(kept ? 'secretKept' : 'notSet')}</option>
          {(field.enum ?? []).map((option) => (
            <option key={option} value={option}>
              {option}
            </option>
          ))}
        </select>
      ) : (
        <Input
          id={id}
          type={
            field.secret
              ? 'password'
              : field.type === 'string'
                ? 'text'
                : 'number'
          }
          step={field.type === 'integer' ? 1 : 'any'}
          autoComplete="off"
          required={field.required && !kept}
          placeholder={kept ? t('secretKept') : undefined}
          value={String(value ?? '')}
          onChange={(e) => onChange(e.target.value)}
        />
      )}
      {isSet ? (
        <div className="flex flex-wrap items-center gap-2">
          <Button
            type="button"
            size="sm"
            variant="outline"
            aria-describedby={`${id}-name`}
            onClick={() => onChange(kept ? null : '')}
          >
            {t(kept ? 'clearSecret' : 'clearUndo')}
          </Button>
          {kept ? null : (
            <p role="status" className="text-muted-foreground">
              {t('clearPending')}
            </p>
          )}
        </div>
      ) : null}
      {field.description ? (
        <p className="break-words text-muted-foreground">{field.description}</p>
      ) : null}
      {value !== previous && previous !== '' && !field.secret && !isSet ? (
        <p className="break-all text-muted-foreground">
          {t('was', { value: String(previous) })}
        </p>
      ) : null}
    </div>
  )
}

function ConfigForm({
  name,
  data,
  save,
  onClose,
}: Readonly<{
  name: string
  data: PluginConfig
  save: ReturnType<typeof useSavePluginConfig>
  onClose: () => void
}>) {
  const { t } = useTranslation('pluginConfig')
  const jsonId = useId()
  const asForm =
    data.schema_available &&
    data.schema.length > 0 &&
    data.schema.every((f) => f.type !== 'json')
  const [first] = useState(() => initialValues(data))
  const [values, setValues] = useState(first)
  const original = JSON.stringify(data.config, null, 2)
  const [text, setText] = useState(original)
  const [invalid, setInvalid] = useState<
    'invalidJson' | 'inexactNumber' | null
  >(null)
  const hosts =
    save.error instanceof PluginHostsError ? save.error.hosts : undefined

  function submit(event: FormEvent) {
    event.preventDefault()
    const config = asForm ? fromForm(data, values) : parseObject(text)
    const problem = !config
      ? 'invalidJson'
      : hasInexactNumber(config)
        ? 'inexactNumber'
        : null
    setInvalid(problem)
    if (!config || problem) return
    save.mutate(
      { config, confirm_hosts: hosts, revision: data.revision },
      {
        onSuccess: (result) => {
          toast.add({
            type: 'success',
            title: t(result.restarted ? 'savedRestarted' : 'saved', { name }),
          })
          onClose()
        },
      },
    )
  }

  // A new edit drops a pending host confirmation, so only what was shown is confirmed.
  function edited() {
    if (save.error) save.reset()
  }

  return (
    <form className="grid gap-3 text-sm" onSubmit={submit}>
      {asForm ? (
        data.schema.map((f) => (
          <Field
            key={f.name}
            field={f}
            // null means the saved secret is being removed, so it must stay null.
            value={
              values[f.name] === undefined ? '' : (values[f.name] as Value)
            }
            previous={first[f.name] ?? ''}
            isSet={data.secret_set.includes(f.name)}
            onChange={(v) => {
              edited()
              setValues((current) => ({ ...current, [f.name]: v }))
            }}
          />
        ))
      ) : (
        <div className="grid gap-1">
          {data.schema_available ? null : <p>{t('noSchema')}</p>}
          <label htmlFor={jsonId} className="font-medium">
            {t('jsonLabel')}
          </label>
          <Textarea
            id={jsonId}
            rows={10}
            spellCheck={false}
            className="font-mono"
            value={text}
            onChange={(e) => {
              edited()
              setText(e.target.value)
            }}
          />
          {data.secret_set.length > 0 ? (
            <p className="break-all text-muted-foreground">
              {t('secretSet', { list: data.secret_set.join(', ') })}
            </p>
          ) : null}
          {text !== original ? (
            <details>
              <summary className="cursor-pointer">{t('previous')}</summary>
              <pre className="max-h-40 overflow-auto rounded bg-muted p-2 text-xs">
                {original}
              </pre>
            </details>
          ) : null}
        </div>
      )}
      <p className="text-muted-foreground">{t('secretsBelong')}</p>
      {invalid ? (
        <p role="alert" className="text-destructive">
          {t(invalid)}
        </p>
      ) : null}
      {hosts ? (
        <div role="alert" className="grid gap-1">
          <p className="font-medium">{t('hostsTitle')}</p>
          <ul className="grid gap-0.5 ps-3">
            {hosts.map((host) => (
              <li key={host} className="break-all">
                <code>{host}</code>
              </li>
            ))}
          </ul>
        </div>
      ) : save.error ? (
        <p role="alert" className="break-words text-destructive">
          {save.error.message}
        </p>
      ) : null}
      <ModalFooter>
        <Button type="button" variant="outline" onClick={onClose}>
          {t('cancel')}
        </Button>
        <Button type="submit" disabled={save.isPending}>
          {t(save.isPending ? 'saving' : hosts ? 'saveHosts' : 'save')}
        </Button>
      </ModalFooter>
    </form>
  )
}

export function PluginConfigDialog({
  name,
  onClose,
}: Readonly<{ name: string; onClose: () => void }>) {
  const { t } = useTranslation('pluginConfig')
  const config = usePluginConfig(name)
  const save = useSavePluginConfig(name)
  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
      keepOpenOnOutsidePress
      size="md"
      title={t('title', { name })}
      subtitle={t('subtitle')}
    >
      {config.data ? (
        <ConfigForm
          key={config.data.revision}
          name={name}
          data={config.data}
          save={save}
          onClose={onClose}
        />
      ) : config.error ? (
        <div role="alert" className="grid gap-2 text-sm text-destructive">
          <p className="break-words">
            {t('unreadable')} {config.error.message}
          </p>
          <Button
            type="button"
            size="sm"
            variant="outline"
            className="justify-self-start"
            onClick={() => void config.refetch()}
          >
            {t('retry')}
          </Button>
        </div>
      ) : (
        <p className="text-sm">{t('loading')}</p>
      )}
    </ModalShell>
  )
}

// ref: f86ffe8aab50
