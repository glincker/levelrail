import { useState, type FormEvent } from 'react'
import { useQuery } from '@tanstack/react-query'
import {
  FileCodeGlassIcon,
  GlobeGlassIcon,
  LockGlassIcon,
} from '@thesvg/ui-react'
import { BrandIcon } from '@/components/BrandIcon'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { optionCardClass } from '@/components/ui/option-card'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { gitConnectionsQueryOptions } from '../../../queries/gitConnections'
import {
  useCheckProxyRepo,
  useConnectProxyRepo,
  type ProxyEngine,
  type ProxyRepoRequest,
} from '../../../queries/proxyRepos'
import { CheckResult } from './CheckResult'
import {
  branchError,
  connectionsFor,
  nameError,
  pathError,
  urlError,
} from './validate'

const EMPTY: ProxyRepoRequest = {
  name: '',
  repo_url: '',
  branch: 'main',
  path: '',
  engine: 'nginx',
  target: '',
  connection_id: '',
}

const ENGINES: readonly [ProxyEngine, string][] = [
  ['nginx', 'nginx'],
  ['haproxy', 'HAProxy'],
  ['traefik', 'Traefik'],
]

const STEPS = ['source', 'target', 'result'] as const
type Step = (typeof STEPS)[number]

function Field({
  id,
  label,
  hint,
  error,
  value,
  placeholder,
  onChange,
}: {
  id: keyof ProxyRepoRequest
  label: string
  hint?: string
  error: string | null
  value: string
  placeholder?: string
  onChange: (value: string) => void
}) {
  const inputId = `proxy-repo-${id}`
  const noteId = `${inputId}-note`
  return (
    <div className="space-y-1">
      <Label htmlFor={inputId}>{label}</Label>
      <Input
        id={inputId}
        value={value}
        placeholder={placeholder}
        autoComplete="off"
        spellCheck={false}
        aria-invalid={error ? true : undefined}
        aria-describedby={error || hint ? noteId : undefined}
        onChange={(e) => {
          onChange(e.target.value)
        }}
      />
      {error || hint ? (
        <p
          id={noteId}
          className={
            error ? 'text-xs text-tone-danger' : 'text-xs text-muted-foreground'
          }
        >
          {error ?? hint}
        </p>
      ) : null}
    </div>
  )
}

function EngineMark({ engine }: { engine: ProxyEngine }) {
  if (engine === 'haproxy') return <FileCodeGlassIcon className="size-5" />
  return <BrandIcon name={engine} className="size-5" />
}

export default function ConnectRepoDialog({
  takenNames,
  onClose,
}: {
  takenNames: readonly string[]
  onClose: () => void
}) {
  const t = useUntypedNamespaceT('proxyRepos')
  const [form, setForm] = useState(EMPTY)
  const [step, setStep] = useState<Step>('source')
  const [touched, setTouched] = useState(false)
  const connect = useConnectProxyRepo()
  const check = useCheckProxyRepo()
  const connections = useQuery(gitConnectionsQueryOptions())
  const usable = connectionsFor(form.repo_url, connections.data ?? [])
  const connectionID = usable.some((c) => c.id === form.connection_id)
    ? form.connection_id
    : ''
  const set = (patch: Partial<ProxyRepoRequest>) => {
    setForm((f) => ({ ...f, ...patch }))
  }
  // An untouched empty field is not an error yet.
  const shown = (key: string | null, value: string) =>
    key && (touched || value !== '') ? t(key) : null

  const errors = {
    name: connect.isSuccess ? null : nameError(form.name, takenNames),
    repo_url: urlError(form.repo_url),
    branch: branchError(form.branch),
    path: pathError(form.path),
  }

  function submit(event: FormEvent) {
    event.preventDefault()
    if (step === 'source') {
      if (errors.name || errors.repo_url) {
        setTouched(true)
        return
      }
      setTouched(false)
      setStep('target')
      return
    }
    if (errors.branch || errors.path) return
    connect.mutate(
      { ...form, connection_id: connectionID },
      {
        onSuccess: (repo) => {
          setStep('result')
          check.mutate(repo.name)
        },
      },
    )
  }

  return (
    <ModalShell
      open
      size="md"
      title={t('connect')}
      subtitle={t(`step.${step}`, {
        current: STEPS.indexOf(step) + 1,
        total: STEPS.length,
      })}
      keepOpenOnOutsidePress
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
    >
      <form className="space-y-4" onSubmit={submit} noValidate>
        {step === 'source' ? (
          <>
            <Field
              id="repo_url"
              label={t('field.repo_url')}
              placeholder="https://github.com/acme/edge-proxy.git"
              value={form.repo_url}
              error={shown(errors.repo_url, form.repo_url)}
              onChange={(repo_url) => {
                set({ repo_url })
              }}
            />
            <Field
              id="name"
              label={t('field.name')}
              hint={t('hint.name')}
              value={form.name}
              error={shown(errors.name, form.name)}
              onChange={(name) => {
                set({ name })
              }}
            />
            <fieldset className="space-y-2">
              <legend className="text-sm font-medium">
                {t('field.connection')}
              </legend>
              <div className="grid gap-2 sm:grid-cols-2">
                {[{ id: '', label: t('publicRepo'), host: '' }, ...usable].map(
                  (c) => (
                    <button
                      key={c.id}
                      type="button"
                      aria-pressed={connectionID === c.id}
                      className={optionCardClass(
                        connectionID === c.id,
                        'flex items-center gap-2 p-3 text-sm',
                      )}
                      onClick={() => {
                        set({ connection_id: c.id })
                      }}
                    >
                      {c.id ? (
                        <LockGlassIcon className="size-5 shrink-0" />
                      ) : (
                        <GlobeGlassIcon className="size-5 shrink-0" />
                      )}
                      <span className="min-w-0 break-words">
                        {c.label || c.host}
                      </span>
                    </button>
                  ),
                )}
              </div>
              <p className="text-xs text-muted-foreground">
                {usable.length === 0
                  ? t('hint.noConnection')
                  : t('hint.connection')}
              </p>
            </fieldset>
          </>
        ) : null}
        {step === 'target' ? (
          <>
            <div className="grid gap-3 sm:grid-cols-2">
              <Field
                id="branch"
                label={t('field.branch')}
                placeholder="main"
                value={form.branch}
                error={shown(errors.branch, form.branch)}
                onChange={(branch) => {
                  set({ branch })
                }}
              />
              <Field
                id="path"
                label={t('field.path')}
                hint={t('hint.path')}
                placeholder="nginx"
                value={form.path}
                error={shown(errors.path, form.path)}
                onChange={(path) => {
                  set({ path })
                }}
              />
            </div>
            <fieldset className="space-y-2">
              <legend className="text-sm font-medium">
                {t('field.engine')}
              </legend>
              <div className="grid gap-2 sm:grid-cols-3">
                {ENGINES.map(([value, label]) => (
                  <button
                    key={value}
                    type="button"
                    aria-pressed={form.engine === value}
                    className={optionCardClass(
                      form.engine === value,
                      'flex flex-col gap-2 p-3',
                    )}
                    onClick={() => {
                      set({ engine: value })
                    }}
                  >
                    <span className="flex items-center gap-2 text-sm font-medium">
                      <EngineMark engine={value} />
                      {label}
                    </span>
                    <span className="text-xs text-muted-foreground">
                      {t(`engine.${value}`)}
                    </span>
                  </button>
                ))}
              </div>
            </fieldset>
          </>
        ) : null}
        {step === 'result' ? (
          <CheckResult
            release={check.data}
            pending={check.isPending}
            error={check.error?.message}
          />
        ) : null}
        {connect.error ? (
          <p role="alert" className="text-sm text-tone-danger">
            {connect.error.message}
          </p>
        ) : null}
        <ModalFooter>
          {step === 'source' ? (
            <>
              <Button type="button" variant="outline" onClick={onClose}>
                {t('cancel')}
              </Button>
              <Button type="submit" writeAction>
                {t('next')}
              </Button>
            </>
          ) : null}
          {step === 'target' ? (
            <>
              <Button
                type="button"
                variant="outline"
                onClick={() => {
                  connect.reset()
                  setStep('source')
                }}
              >
                {t('back')}
              </Button>
              <Button type="submit" writeAction disabled={connect.isPending}>
                {t('connectAndCheck')}
              </Button>
            </>
          ) : null}
          {step === 'result' ? (
            <Button type="button" onClick={onClose}>
              {t('done')}
            </Button>
          ) : null}
        </ModalFooter>
      </form>
    </ModalShell>
  )
}

// ref: 945ab91517f3
