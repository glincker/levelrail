import { useId, useMemo, useState, type FormEvent } from 'react'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { Button } from '@/components/ui/button'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { Field, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Textarea } from '@/components/ui/textarea'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { useAppListOptional } from '../../queries/apps'
import {
  useCreateSandbox,
  type CreateSandboxInput,
} from '../../queries/sandboxes'
import { rememberChoice, useDefaultChoice } from '../../hooks/useDefaultChoice'

const SECONDS_PER_HOUR = 3600

const ENV_LINE = /^([A-Za-z_][A-Za-z0-9_]*)=(.*)$/

// Returns the first bad line number instead of dropping it silently.
function parseEnv(text: string): { env: Record<string, string>; bad?: number } {
  const env: Record<string, string> = {}
  for (const [i, line] of text.split('\n').entries()) {
    if (line.trim() === '') continue
    const [, key, value] = ENV_LINE.exec(line.trim()) ?? []
    if (!key) return { env, bad: i + 1 }
    env[key] = value ?? ''
  }
  return { env }
}

interface SourceOption {
  value: string
  kind: 'app' | 'environment'
  id: string
  label: string
}

export interface SandboxPrefill {
  source: string
  ref: string
}

function CreateForm({
  initial,
  onDone,
}: {
  initial?: SandboxPrefill
  onDone: () => void
}) {
  const formId = useId()
  const t = useUntypedNamespaceT('sandboxes')
  const te = useUntypedNamespaceT('aiAssistant')
  const apps = useAppListOptional()
  const create = useCreateSandbox()
  const [source, setSource] = useState(initial?.source ?? '')
  const [ref, setRef] = useState(initial?.ref ?? 'main')
  const [name, setName] = useState('')
  const [hours, setHours] = useState('')
  const [envText, setEnvText] = useState('')
  const [error, setError] = useState<string | null>(null)

  // Environments come from the apps already listed, so no second query is needed.
  const options = useMemo<SourceOption[]>(() => {
    const list = apps.data ?? []
    const envs = new Map<string, string>()
    for (const a of list) {
      if (a.environment_id) {
        envs.set(a.environment_id, a.environment_name || a.environment_id)
      }
    }
    return [
      ...[...envs].map(([id, label]) => ({
        value: `environment:${id}`,
        kind: 'environment' as const,
        id,
        label: t('create.sourceEnvironment', { name: label }),
      })),
      ...list.map((a) => ({
        value: `app:${a.name}`,
        kind: 'app' as const,
        id: a.name,
        label: t('create.sourceApp', { name: a.name }),
      })),
    ]
    // t is stable per language and only formats labels.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [apps.data])

  useDefaultChoice(
    'sandboxSource',
    options.map((o) => ({ id: o.value })),
    source,
    setSource,
  )

  const chosen =
    options.find((o) => o.value === source) ??
    (source === '' && options.length === 1 ? options[0] : undefined)

  function submit(e: FormEvent) {
    e.preventDefault()
    if (!chosen) {
      setError(t('create.errSource'))
      return
    }
    if (!ref.trim()) {
      setError(t('create.errRef'))
      return
    }
    const h = hours.trim() === '' ? null : Number(hours)
    if (h !== null && (!Number.isFinite(h) || h <= 0)) {
      setError(t('create.errTtl'))
      return
    }
    const { env, bad } = parseEnv(envText)
    if (bad !== undefined) {
      setError(te('sandboxEnv.invalid', { line: bad }))
      return
    }
    setError(null)
    rememberChoice('sandboxSource', chosen.value)
    const body: CreateSandboxInput = {
      ref: ref.trim(),
      ...(chosen.kind === 'app'
        ? { source_app: chosen.id }
        : { source_environment_id: chosen.id }),
      ...(name.trim() ? { name: name.trim() } : {}),
      ...(h !== null ? { ttl_seconds: Math.round(h * SECONDS_PER_HOUR) } : {}),
      ...(Object.keys(env).length > 0 ? { env } : {}),
    }
    create.mutate(body, { onSuccess: onDone })
  }

  const message = error ?? (create.isError ? create.error.message : null)

  return (
    <form
      id={formId}
      onSubmit={submit}
      className="space-y-3"
      aria-label={t('create.formLabel')}
    >
      <div className="grid gap-3 sm:grid-cols-2">
        <Field>
          <FieldLabel htmlFor="sb-source">{t('create.source')}</FieldLabel>
          <Select
            value={chosen?.value ?? ''}
            onValueChange={(v) => {
              setSource(v ?? '')
            }}
          >
            <SelectTrigger id="sb-source" className="w-full">
              <SelectValue placeholder={t('create.sourcePlaceholder')} />
            </SelectTrigger>
            <SelectContent>
              {options.map((o) => (
                <SelectItem key={o.value} value={o.value}>
                  {o.label}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </Field>
        <Field>
          <FieldLabel htmlFor="sb-ref">{t('create.ref')}</FieldLabel>
          <Input
            id="sb-ref"
            value={ref}
            autoComplete="off"
            onChange={(e) => {
              setRef(e.target.value)
            }}
          />
        </Field>
        <Field>
          <FieldLabel htmlFor="sb-name">{t('create.name')}</FieldLabel>
          <Input
            id="sb-name"
            value={name}
            autoComplete="off"
            placeholder={t('create.namePlaceholder')}
            onChange={(e) => {
              setName(e.target.value)
            }}
          />
        </Field>
        <Field>
          <FieldLabel htmlFor="sb-ttl">{t('create.ttlHours')}</FieldLabel>
          <Input
            id="sb-ttl"
            type="number"
            min={0}
            step="any"
            inputMode="decimal"
            value={hours}
            placeholder={t('create.ttlPlaceholder')}
            onChange={(e) => {
              setHours(e.target.value)
            }}
          />
        </Field>
      </div>
      <Field>
        <FieldLabel htmlFor="sb-env">{te('sandboxEnv.label')}</FieldLabel>
        <Textarea
          id="sb-env"
          value={envText}
          autoComplete="off"
          spellCheck={false}
          className="font-mono text-xs"
          aria-describedby="sb-env-hint"
          onChange={(e) => {
            setEnvText(e.target.value)
          }}
        />
        <p id="sb-env-hint" className="text-muted-foreground text-xs">
          {te('sandboxEnv.hint')}
        </p>
      </Field>
      <p className="text-muted-foreground text-xs">{t('create.hint')}</p>
      {message ? (
        <p role="alert" className="text-destructive text-sm">
          {message}
        </p>
      ) : null}
      <ModalFooter>
        <Button type="submit" form={formId} disabled={create.isPending}>
          {create.isPending ? t('create.creating') : t('create.submit')}
        </Button>
      </ModalFooter>
    </form>
  )
}

// With `initial` it is a retry of an earlier sandbox: same source and ref.
export function CreateSandboxDialog({ initial }: { initial?: SandboxPrefill }) {
  const t = useUntypedNamespaceT('sandboxes')
  const [open, setOpen] = useState(false)
  return (
    <>
      <Button
        size={initial ? 'xs' : 'default'}
        variant={initial ? 'outline' : 'default'}
        onClick={() => {
          setOpen(true)
        }}
      >
        {t(initial ? 'create.retry' : 'create.trigger')}
      </Button>
      <ModalShell
        open={open}
        onOpenChange={setOpen}
        size="md"
        title={t('create.title')}
        subtitle={t('create.description')}
        focusBody
      >
        <div className="grid gap-4">
          <CreateForm
            initial={initial}
            onDone={() => {
              setOpen(false)
            }}
          />
        </div>
      </ModalShell>
    </>
  )
}

// ref: 6e81466cba3b
