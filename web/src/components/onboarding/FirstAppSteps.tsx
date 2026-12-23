import { useEffect, useRef, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { CopyGlassIcon, RocketGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { useUntypedNamespaceT } from '../../i18n/untypedNamespaceT'
import { appListQueryOptions, useCreateApp } from '../../queries/apps'
import { triggerBuild } from '../../queries/builds'
import { useAccessSetup } from '../../queries/accessSetup'
import { useAppNetwork } from '../../queries/appNetwork'
import { useAppUrls } from '../../queries/appUrls'
import { useDeployServiceTemplateNow } from '../../queries/serviceTemplates'
import {
  APP_POLL_INTERVAL_MS,
  APP_SLOW_AFTER_MS,
  SAMPLE_TEMPLATE_ID,
  firstAppAddress,
  firstAppPhase,
} from '../../lib/firstApp'
import {
  DEFAULT_VALUES,
  buildInputFrom,
  connectGitSourceFor,
  createAppFromGitSchema,
  repoSlugFrom,
} from '../../lib/createAppFromGit'
import { copyText } from '../../lib/clipboard'
import { setVisibleInterval } from '../../lib/pageVisibility'
import { FirstAppStatus } from '../getStarted/FirstAppStatus'
import { useDomainUrl } from '../overview/useAppUrl'

type SourceKind = 'git' | 'image' | 'template'
const SOURCES: SourceKind[] = ['template', 'image', 'git']
const STEPS = ['source', 'domain', 'deploy'] as const
// Pending tag mirrors the git create form: the first build replaces it.
const PENDING_TAG = 'pending-build'
const DEFAULT_PORT = { git: '3000', image: '80', template: '' } as const
const DEFAULT_REF = 'main'
const NAME_CLEAN = /[^a-z0-9-]+/g

/** nameFromImage turns "ghcr.io/org/web:1.2" into "web". */
function nameFromImage(image: string): string {
  const last = image.trim().split('/').pop() ?? ''
  return last
    .split(/[:@]/)[0]!
    .toLowerCase()
    .replace(NAME_CLEAN, '-')
    .replace(/^-+|-+$/g, '')
}

const nowMs = () => Date.now()

function deriveName(kind: SourceKind, value: string): string {
  if (kind === 'template') return SAMPLE_TEMPLATE_ID
  return kind === 'git' ? repoSlugFrom(value) : nameFromImage(value)
}

function CopyAddress({ appName }: { appName: string }) {
  const t = useUntypedNamespaceT('onboarding')
  const { data: network } = useAppNetwork(appName)
  const { data: urls } = useAppUrls(appName)
  const toUrl = useDomainUrl()
  const { data: apps } = useQuery(appListQueryOptions())
  const app = (apps ?? []).find((a) => a.name === appName)
  const url = app
    ? firstAppAddress(app, network, urls, window.location.hostname, true, toUrl)
        ?.url
    : undefined
  if (!url) return null
  return (
    <Button
      size="sm"
      variant="outline"
      className="max-sm:min-h-11"
      onClick={() => {
        void copyText(url, undefined, { title: t('first.copied') })
      }}
    >
      <CopyGlassIcon aria-hidden="true" size="1.2em" />
      {t('first.copy')}
    </Button>
  )
}

function Progress({ name, since }: { name: string; since: number }) {
  const apps = useQuery({
    ...appListQueryOptions(),
    refetchInterval: (q) =>
      (q.state.data ?? []).find((a) => a.name === name)?.status.variant ===
      'success'
        ? false
        : APP_POLL_INTERVAL_MS,
  })
  const [now, setNow] = useState(since)
  // A tick lets a stuck deploy turn slow without new data.
  useEffect(() => {
    const stop = setVisibleInterval(() => setNow(nowMs()), APP_POLL_INTERVAL_MS)
    return () => stop()
  }, [])
  const app = (apps.data ?? []).find((a) => a.name === name)
  if (!app) return null
  const phase = firstAppPhase(app, since, now, APP_SLOW_AFTER_MS)
  return (
    <div className="space-y-2" aria-live="polite">
      <FirstAppStatus app={app} phase={phase} />
      {phase === 'live' ? <CopyAddress appName={name} /> : null}
    </div>
  )
}

/** FirstAppSteps guides an empty canvas from a source to a live URL in three steps. */
export function FirstAppSteps() {
  const t = useUntypedNamespaceT('onboarding')
  const apps = useQuery(appListQueryOptions())
  const access = useAccessSetup()
  const createApp = useCreateApp()
  const deployTemplate = useDeployServiceTemplateNow()
  const [step, setStep] = useState(0)
  const [kind, setKind] = useState<SourceKind>('template')
  const [source, setSource] = useState('')
  const [nameEdit, setNameEdit] = useState<string | null>(null)
  const [port, setPort] = useState<string>(DEFAULT_PORT.template)
  const [domainEdit, setDomainEdit] = useState<string | null>(null)
  const [started, setStarted] = useState<{ name: string; at: number } | null>(
    null,
  )
  const [busy, setBusy] = useState(false)
  const [engaged, setEngaged] = useState(false)
  const [error, setError] = useState('')
  const heading = useRef<HTMLHeadingElement>(null)
  const moved = useRef(false)
  const inFlight = useRef(false)
  // Steps already done for this name, so a retry resumes instead of re-creating.
  const done = useRef({ created: '', connected: '' })

  useEffect(() => {
    if (moved.current) heading.current?.focus()
    moved.current = true
  }, [step])

  const name = nameEdit ?? deriveName(kind, source)
  const base = access.data?.current.apps_base_domain ?? ''
  const generated = base && name ? `${name}.${base}` : ''
  const domain = (domainEdit ?? generated).trim()
  const domainCheck = createAppFromGitSchema.shape.domain.safeParse(domain)
  const domainError = domainCheck.success ? '' : t('first.domain.invalid')
  const sourceReady =
    kind === 'template' || (source.trim() !== '' && name !== '')

  // Hide once the canvas has apps, unless this panel is mid-deploy.
  if (!started && !engaged && (apps.isLoading || (apps.data ?? []).length > 0))
    return null

  const pick = (next: SourceKind) => {
    setKind(next)
    setSource('')
    setNameEdit(null)
    setPort(DEFAULT_PORT[next])
  }

  const run = async () => {
    if (inFlight.current) return
    inFlight.current = true
    setBusy(true)
    setEngaged(true)
    setError('')
    try {
      const domains = domain && kind !== 'template' ? [domain] : undefined
      let appName = name
      if (kind === 'template') {
        const result = await deployTemplate.mutateAsync(SAMPLE_TEMPLATE_ID)
        appName = result.services[0]?.name ?? result.app_id
      } else if (kind === 'image') {
        if (done.current.created !== name) {
          await createApp.mutateAsync({
            name,
            image: source.trim(),
            port: Number(port),
            domains,
          })
          done.current.created = name
        }
      } else {
        const values = createAppFromGitSchema.parse({
          ...DEFAULT_VALUES,
          name,
          port,
          repoUrl: source,
          ref: DEFAULT_REF,
          domain,
          healthCheckEnabled: false,
        })
        if (done.current.created !== name) {
          await createApp.mutateAsync({
            name,
            image: `${name}:${PENDING_TAG}`,
            port: Number(port),
            domains,
          })
          done.current.created = name
        }
        if (done.current.connected !== name) {
          await connectGitSourceFor(name, values, null)
          done.current.connected = name
        }
        await triggerBuild(name, buildInputFrom(values, undefined))
      }
      setStarted({ name: appName, at: nowMs() })
    } catch (err) {
      setError(err instanceof Error ? err.message : t('first.unknownError'))
    } finally {
      setBusy(false)
      inFlight.current = false
    }
  }

  const stepLabel = (i: number) => t(`first.steps.${STEPS[i]}`)
  const portBad =
    kind !== 'template' &&
    !(Number(port) >= 1 && Number(port) <= 65535 && Number.isInteger(+port))

  return (
    <section
      aria-label={t('first.title')}
      className="fixed inset-x-4 bottom-20 z-40 flex max-w-lg flex-col gap-3 rounded-xl border border-border bg-card p-4 shadow-lg md:right-auto md:bottom-4 md:left-4 md:w-[26rem]"
    >
      <div className="flex items-center gap-2">
        <RocketGlassIcon aria-hidden="true" className="size-5 text-primary" />
        <h2 className="text-sm font-semibold">{t('first.title')}</h2>
      </div>
      <ol className="flex gap-3 text-xs text-muted-foreground">
        {STEPS.map((s, i) => (
          <li
            key={s}
            aria-current={i === step ? 'step' : undefined}
            className={i === step ? 'font-semibold text-foreground' : ''}
          >
            {i + 1}. {stepLabel(i)}
          </li>
        ))}
      </ol>
      {started ? (
        <Progress name={started.name} since={started.at} />
      ) : (
        <fieldset className="flex flex-col gap-2 border-0 p-0">
          <legend className="sr-only">{stepLabel(step)}</legend>
          <h3
            ref={heading}
            tabIndex={-1}
            className="text-sm font-medium outline-hidden focus-visible:ring-2 focus-visible:ring-ring"
          >
            {t(`first.${STEPS[step]}.title`)}
          </h3>
          {step === 0 ? (
            <>
              <fieldset className="flex flex-wrap gap-1 border-0 p-0">
                <legend className="sr-only">{t('first.source.kind')}</legend>
                {SOURCES.map((k) => (
                  <label
                    key={k}
                    className={`inline-flex cursor-pointer items-center rounded-md border border-border px-3 py-1 text-sm has-[:focus-visible]:ring-2 has-[:focus-visible]:ring-ring max-sm:min-h-11 ${
                      kind === k
                        ? 'bg-primary text-primary-foreground'
                        : 'bg-background text-foreground'
                    }`}
                  >
                    <input
                      type="radio"
                      name="first-source-kind"
                      className="sr-only"
                      checked={kind === k}
                      onChange={() => pick(k)}
                    />
                    {t(`first.source.${k}`)}
                  </label>
                ))}
              </fieldset>
              {kind === 'template' ? (
                <p className="text-xs text-muted-foreground">
                  {t('first.source.templateHint')}
                </p>
              ) : (
                <div className="flex flex-wrap items-end gap-2">
                  <div className="min-w-0 flex-1 space-y-1">
                    <Label htmlFor="first-source">
                      {t(`first.source.${kind}Label`)}
                    </Label>
                    <Input
                      id="first-source"
                      value={source}
                      placeholder={t(`first.source.${kind}Placeholder`)}
                      onChange={(e) => {
                        setSource(e.target.value)
                        setNameEdit(null)
                      }}
                    />
                  </div>
                  <div className="w-20 space-y-1">
                    <Label htmlFor="first-port">{t('first.source.port')}</Label>
                    <Input
                      id="first-port"
                      inputMode="numeric"
                      value={port}
                      aria-invalid={portBad}
                      onChange={(e) => setPort(e.target.value)}
                    />
                  </div>
                </div>
              )}
              {kind !== 'template' ? (
                <div className="space-y-1">
                  <Label htmlFor="first-name">{t('first.source.name')}</Label>
                  <Input
                    id="first-name"
                    value={name}
                    onChange={(e) => setNameEdit(e.target.value)}
                  />
                </div>
              ) : null}
            </>
          ) : null}
          {step === 1 ? (
            kind === 'template' ? (
              <p className="text-xs text-muted-foreground">
                {t('first.domain.templateHint')}
              </p>
            ) : (
              <div className="space-y-1">
                <Label htmlFor="first-domain">{t('first.domain.label')}</Label>
                <Input
                  id="first-domain"
                  value={domainEdit ?? generated}
                  placeholder={t('first.domain.placeholder')}
                  aria-invalid={domainError !== ''}
                  aria-describedby="first-domain-help"
                  onChange={(e) => setDomainEdit(e.target.value)}
                />
                <p
                  id="first-domain-help"
                  className={
                    domainError
                      ? 'text-xs text-destructive'
                      : 'text-xs text-muted-foreground'
                  }
                >
                  {domainError ||
                    (generated
                      ? t('first.domain.generated')
                      : t('first.domain.plain'))}
                </p>
              </div>
            )
          ) : null}
          {step === 2 ? (
            <p className="text-sm text-muted-foreground">
              {t('first.deploy.summary', {
                name,
                where: domain || t('first.deploy.portUrl'),
              })}
            </p>
          ) : null}
          {error ? (
            <p role="alert" className="text-sm text-destructive">
              {t('first.deploy.failed', { message: error })}
            </p>
          ) : null}
          <div className="flex gap-2">
            {step > 0 ? (
              <Button
                size="sm"
                variant="ghost"
                className="max-sm:min-h-11"
                onClick={() => setStep(step - 1)}
              >
                {t('first.back')}
              </Button>
            ) : null}
            {step < 2 ? (
              <Button
                size="sm"
                className="max-sm:min-h-11"
                disabled={
                  step === 0 ? !sourceReady || portBad : domainError !== ''
                }
                onClick={() => setStep(step + 1)}
              >
                {t('first.next')}
              </Button>
            ) : (
              <Button
                size="sm"
                className="max-sm:min-h-11"
                disabled={busy}
                onClick={() => void run()}
              >
                {busy
                  ? t('first.deploy.running')
                  : error
                    ? t('first.deploy.retry')
                    : t('first.deploy.cta')}
              </Button>
            )}
          </div>
        </fieldset>
      )}
    </section>
  )
}

// ref: edec86f27744
