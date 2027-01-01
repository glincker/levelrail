import { LoadError } from '@/components/LoadError'
import { useEffect, Suspense, lazy, useMemo, useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  CircleAlertGlassIcon,
  CircleCheckGlassIcon,
  EllipsisGlassIcon,
  ExternalLinkGlassIcon,
  FileSearchGlassIcon,
  LockGlassIcon,
  RefreshCwGlassIcon,
  StethoscopeGlassIcon,
} from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button, buttonVariants } from '@/components/ui/button'
import { DialogDescription, DialogTitle } from '@/components/ui/dialog'
import {
  ModalFooter,
  ModalHeader,
  ModalShell,
} from '@/components/ui/modal-shell'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { SegmentedControl } from '@/components/ui/segmented-control'
import { Field, FieldError, FieldHint, FieldLabel } from '@/components/ui/field'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Textarea } from '@/components/ui/textarea'
import { FormErrorSummary } from '@/components/ui/form-error-summary'
import { addDomainsIndependently, type BulkAddOutcome } from '../lib/domainBulk'
import { domainNextStep } from '../lib/domainNextStep'
import {
  analyzeDomainList,
  createDomainListSchema,
  type DomainIssue,
} from '../lib/domainListSchema'
import { useAppForm } from '../hooks/useAppForm'
import { useEditAppDomains } from '../queries/appEnvironmentDomains'
import { domainCheckQueryOptions, recheckDomain } from '../queries/domainCheck'
import { GetCertificateButton } from './GetCertificateButton'
import type { EditDomainsResult } from '../queries/appEnvironmentDomains'
import { DomainDnsSetup } from './dns/DomainDnsSetup'
import { DomainCheckPanel } from './DomainDnsCheck'
import { DomainDnsStatusBadge } from './DomainDnsStatusBadge'
import { useIsDemo } from '../hooks/useDemo'
import { DemoSampleDnsCheck } from './demo/DemoSampleResults'
import { GoLivePanel } from './GoLivePanel'
import { SmartHostname } from './domainAttach/SmartHostname'
import { DomainConnectButton } from './platform/DomainConnectButton'
import { ServerAddressLine } from './domains/ServerAddressCard'
import { AddDomainWizard } from './domains/AddDomainWizard'
import { LiveDnsHint } from './domains/LiveDnsHint'
import { StandaloneAddBody } from './domains/StandaloneAddBody'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { LevelrailLoader } from '@/components/ui/levelrail-loader'
import { useDomainUrl } from './overview/useAppUrl'

const DomainDiagnosePanel = lazy(() =>
  import('./domains/DomainDiagnosePanel').then((m) => ({
    default: m.DomainDiagnosePanel,
  })),
)

export interface AddDomainsApp {
  name: string
}

function ResultRow({
  appName,
  outcome,
  diagnoseByDefault,
}: {
  appName: string
  outcome: BulkAddOutcome<EditDomainsResult>
  diagnoseByDefault: boolean
}) {
  const queryClient = useQueryClient()
  const { t } = useTranslation('domains')
  const [open, setOpen] = useState(false)
  const [diagnoseOpen, setDiagnoseOpen] = useState(diagnoseByDefault)
  const check = useQuery({
    ...domainCheckQueryOptions(appName, outcome.domain),
    enabled: outcome.ok,
  })
  const [certOpen, setCertOpen] = useState(false)
  const toUrl = useDomainUrl(outcome.ok)
  const next = domainNextStep(check.data)
  if (!outcome.ok) {
    return (
      <li className="flex items-start gap-2 py-2 text-sm">
        <CircleAlertGlassIcon
          className="mt-0.5 size-5 shrink-0 text-destructive"
          aria-hidden="true"
        />
        <div className="min-w-0">
          <TruncatedText
            as="p"
            text={outcome.domain}
            className="truncate font-mono"
          />
          <FieldError className="text-xs">{outcome.error}</FieldError>
        </div>
      </li>
    )
  }
  const primaryAction =
    next === 'diagnose' ? (
      <Button
        type="button"
        size="sm"
        variant="default"
        aria-expanded={diagnoseOpen}
        onClick={() => {
          setDiagnoseOpen((v) => !v)
        }}
      >
        {t('page.row.diagnose')}
      </Button>
    ) : next === 'open_site' ? (
      <a
        href={toUrl(outcome.domain)}
        target="_blank"
        rel="noopener noreferrer"
        className={buttonVariants({ size: 'sm' })}
      >
        <ExternalLinkGlassIcon size="1.4em" />
        {t('goLive.openLive')}
      </a>
    ) : null
  return (
    <li className="py-2 text-sm">
      <div className="flex items-center gap-2">
        <CircleCheckGlassIcon
          className="size-5 shrink-0 text-emerald-600"
          aria-hidden="true"
        />
        <TruncatedText
          as="span"
          text={outcome.domain}
          className="min-w-0 flex-1 truncate font-mono"
        />
        <DomainDnsStatusBadge status={check.data?.status} />
        {primaryAction}
        <DropdownMenu>
          <DropdownMenuTrigger
            render={
              <Button
                type="button"
                variant="ghost"
                size="icon-sm"
                aria-label={t('page.row.actions', { domain: outcome.domain })}
              />
            }
          >
            <EllipsisGlassIcon size="1.4em" />
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end">
            <DropdownMenuItem
              onClick={() => {
                setOpen((v) => !v)
              }}
            >
              <FileSearchGlassIcon size="1.4em" />
              {open
                ? t('page.addDialog.hideRecord')
                : t('page.addDialog.showRecord')}
            </DropdownMenuItem>
            {next !== 'diagnose' ? (
              <DropdownMenuItem
                onClick={() => {
                  setDiagnoseOpen((v) => !v)
                }}
              >
                <StethoscopeGlassIcon size="1.4em" />
                {t('page.row.diagnose')}
              </DropdownMenuItem>
            ) : null}
            {next !== 'get_certificate' ? (
              <DropdownMenuItem
                onClick={() => {
                  setCertOpen(true)
                }}
              >
                <LockGlassIcon size="1.4em" />
                {t('domainCert.action', { ns: 'https' })}
              </DropdownMenuItem>
            ) : null}
          </DropdownMenuContent>
        </DropdownMenu>
        <GetCertificateButton
          domain={outcome.domain}
          variant="default"
          open={certOpen}
          onOpenChange={setCertOpen}
          hideTrigger={next !== 'get_certificate'}
        />
      </div>
      <div className="mt-2 pl-6">
        <GoLivePanel
          app={appName}
          domain={outcome.domain}
          initial={outcome.result.go_live?.[0]}
          dns={outcome.result.dns_results?.[0]}
          hideOpenLink={next === 'open_site'}
        />
      </div>
      <div className="mt-2 pl-6 empty:hidden">
        <DomainConnectButton domain={outcome.domain} kind="app" />
      </div>
      {diagnoseOpen ? (
        <div className="mt-2 pl-6">
          <Suspense fallback={null}>
            <DomainDiagnosePanel domain={outcome.domain} />
          </Suspense>
        </div>
      ) : null}
      {check.isError && !check.data ? (
        <LoadError error={check.error} onRetry={() => void check.refetch()} />
      ) : null}
      {open ? (
        <div className="mt-2">
          <DomainDnsSetup
            kind="app"
            domain={outcome.domain}
            app={appName}
            fallback={
              <DomainCheckPanel
                appName={appName}
                domain={outcome.domain}
                data={check.data}
                isFetching={check.isFetching}
                onRefetch={() => {
                  void recheckDomain(queryClient, appName, outcome.domain)
                }}
              />
            }
          />
        </div>
      ) : null}
    </li>
  )
}

function AddDomainsBody({
  apps,
  claimedBy,
  initialApp,
  onClose,
  onDirtyChange,
}: {
  apps: AddDomainsApp[]
  claimedBy: ReadonlyMap<string, string>
  initialApp?: string
  onClose: () => void
  onDirtyChange: (dirty: boolean) => void
}) {
  const { t } = useTranslation('domains')
  const queryClient = useQueryClient()
  const [outcomes, setOutcomes] = useState<
    BulkAddOutcome<EditDomainsResult>[] | null
  >(null)
  const [retrying, setRetrying] = useState(false)
  const [verifying, setVerifying] = useState(false)
  const schema = useMemo(() => createDomainListSchema(claimedBy), [claimedBy])
  const form = useAppForm(schema, {
    defaultValues: {
      app: initialApp ?? (apps.length === 1 ? (apps[0]?.name ?? '') : ''),
      domains: '',
    },
  })
  const {
    register,
    handleSubmit,
    setFocus,
    watch,
    setValue,
    formState: { errors, touchedFields, isSubmitted, isSubmitting },
  } = form
  const appName = watch('app')
  const text = watch('domains')
  const dirty = text !== '' && !outcomes
  useEffect(() => {
    onDirtyChange(dirty)
    return () => {
      onDirtyChange(false)
    }
  }, [dirty, onDirtyChange])
  const edit = useEditAppDomains(appName)
  const analysis = useMemo(
    () => analyzeDomainList(text, claimedBy),
    [text, claimedBy],
  )

  async function run(domains: string[]) {
    return addDomainsIndependently<EditDomainsResult>(domains, (domain) =>
      edit.mutateAsync({ add: [domain] }),
    )
  }

  const submit = handleSubmit(
    async (values) => {
      const { domains } = analyzeDomainList(values.domains, claimedBy)
      setOutcomes(await run(domains))
    },
    (invalid) => {
      setFocus(invalid.app ? 'app' : 'domains')
    },
  )

  async function retryFailed() {
    const previous = outcomes ?? []
    const failed = previous.filter((o) => !o.ok).map((o) => o.domain)
    setRetrying(true)
    const retried = await run(failed)
    setRetrying(false)
    setOutcomes([...previous.filter((o) => o.ok), ...retried])
  }

  async function verifyAll() {
    setVerifying(true)
    await Promise.all(
      (outcomes ?? [])
        .filter((o) => o.ok)
        .map((o) => recheckDomain(queryClient, appName, o.domain)),
    )
    setVerifying(false)
  }

  if (apps.length === 0) {
    return (
      <>
        <ModalHeader>
          <DialogTitle>{t('page.addDialog.title')}</DialogTitle>
          <DialogDescription>{t('page.addDialog.noApps')}</DialogDescription>
        </ModalHeader>
        <ModalFooter>
          <Button render={<Link to="/apps" />} nativeButton={false}>
            {t('page.empty.noAppsAction')}
          </Button>
        </ModalFooter>
      </>
    )
  }

  if (outcomes) {
    const okCount = outcomes.filter((o) => o.ok).length
    const failedCount = outcomes.length - okCount
    return (
      <>
        <ModalHeader>
          <DialogTitle>{t('page.addDialog.resultsTitle')}</DialogTitle>
          <DialogDescription>
            {t('page.addDialog.resultsBody')}
          </DialogDescription>
        </ModalHeader>
        <p className="text-xs text-muted-foreground">
          {t('page.addDialog.summary', { ok: okCount, failed: failedCount })}
        </p>
        <ul className="max-h-96 divide-y divide-border overflow-auto">
          {outcomes.map((o) => (
            <ResultRow
              key={o.domain}
              appName={appName}
              outcome={o}
              diagnoseByDefault={outcomes.length === 1}
            />
          ))}
        </ul>
        <ModalFooter>
          {failedCount > 0 ? (
            <Button
              type="button"
              variant="outline"
              disabled={retrying}
              onClick={() => {
                void retryFailed()
              }}
            >
              {retrying
                ? t('page.addDialog.submitting')
                : t('page.addDialog.retryFailed')}
            </Button>
          ) : null}
          {okCount > 0 ? (
            <Button
              type="button"
              variant="outline"
              disabled={verifying}
              onClick={() => {
                void verifyAll()
              }}
            >
              <RefreshCwGlassIcon
                size="1.4em"
                className={
                  verifying
                    ? 'animate-spin motion-reduce:animate-none'
                    : undefined
                }
              />
              {verifying
                ? t('page.addDialog.verifying')
                : t('page.addDialog.verify')}
            </Button>
          ) : null}
          <Button type="button" onClick={onClose}>
            {t('page.addDialog.done')}
          </Button>
        </ModalFooter>
      </>
    )
  }

  const showLineErrors = Boolean(touchedFields.domains) || isSubmitted
  const lineIssues = showLineErrors ? analysis.issues : []
  const domainsError = errors.domains?.message
  const emptyError = showLineErrors && domainsError === 'empty'
  const invalid = lineIssues.length > 0 || emptyError
  const canSubmit = appName !== '' && !isSubmitting

  function reasonText(issue: DomainIssue): string {
    if (issue.reason === 'claimed') {
      return issue.owner === appName
        ? t('page.addDialog.errors.claimedHere')
        : t('page.addDialog.errors.claimedOther', { app: issue.owner })
    }
    return t(`page.addDialog.errors.${issue.reason}`)
  }

  return (
    <form
      className="space-y-4"
      noValidate
      onSubmit={(e) => {
        void submit(e)
      }}
    >
      <ModalHeader>
        <DialogTitle>{t('page.addDialog.title')}</DialogTitle>
        <DialogDescription>{t('page.addDialog.description')}</DialogDescription>
      </ModalHeader>

      <FormErrorSummary
        form={form}
        fields={{
          app: { label: t('page.addDialog.app'), id: 'add-domains-app' },
          domains: {
            label: t('page.addDialog.domains'),
            id: 'add-domains-list',
          },
        }}
      />

      <Field data-invalid={Boolean(errors.app)}>
        <FieldLabel htmlFor="add-domains-app">
          {t('page.addDialog.app')}
        </FieldLabel>
        <Select
          value={appName || null}
          onValueChange={(value) => {
            setValue('app', value ?? '', { shouldValidate: isSubmitted })
          }}
        >
          <SelectTrigger id="add-domains-app" className="w-full">
            <SelectValue placeholder={t('page.addDialog.appPlaceholder')} />
          </SelectTrigger>
          <SelectContent>
            {apps.map((a) => (
              <SelectItem key={a.name} value={a.name}>
                {a.name}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        {errors.app ? (
          <FieldError>{t('page.addDialog.errors.appRequired')}</FieldError>
        ) : null}
      </Field>

      <Field data-invalid={invalid}>
        <FieldLabel htmlFor="add-domains-list">
          {t('page.addDialog.domains')}
        </FieldLabel>
        <Textarea
          autoCapitalize="off"
          autoCorrect="off"
          spellCheck={false}
          inputMode="url"
          id="add-domains-list"
          className="min-h-28 font-mono"
          placeholder={t('page.addDialog.domainsPlaceholder')}
          {...register('domains')}
        />
        <SmartHostname
          label={appName}
          value={text}
          onPick={(host) => {
            setValue(
              'domains',
              text.trim() ? `${text.trimEnd()}\n${host}` : host,
              {
                shouldValidate: true,
                shouldTouch: true,
              },
            )
          }}
        />
        <FieldHint id="add-domains-hint">
          {t('page.addDialog.domainsHint')}
        </FieldHint>
        <LiveDnsHint domains={analysis.domains} />
        <div>
          {emptyError ? (
            <FieldError>{t('page.addDialog.errors.empty')}</FieldError>
          ) : null}
          {lineIssues.length > 0 ? (
            <FieldError>
              <ul className="space-y-0.5">
                {lineIssues.map((issue, i) => (
                  <li key={`${issue.value}-${i}`}>
                    <span className="font-mono">{issue.value}</span>
                    <span className="sr-only">{': '}</span>
                    <span className="ml-2">{reasonText(issue)}</span>
                  </li>
                ))}
              </ul>
            </FieldError>
          ) : null}
        </div>
      </Field>

      <p className="text-xs text-muted-foreground" aria-live="polite">
        {t('page.addDialog.ready', { count: analysis.domains.length })}
      </p>

      {edit.isError ? (
        <Alert variant="destructive">
          <AlertDescription>{edit.error.message}</AlertDescription>
        </Alert>
      ) : null}

      <ModalFooter>
        <Button type="submit" disabled={!canSubmit}>
          {isSubmitting ? <LevelrailLoader size="row" decorative /> : null}
          {isSubmitting
            ? t('page.addDialog.submitting')
            : t('page.addDialog.submit', { count: analysis.domains.length })}
        </Button>
      </ModalFooter>
    </form>
  )
}

type AddMode = 'app' | 'proxy'

function ModeSwitch({
  mode,
  onMode,
}: {
  mode: AddMode
  onMode: (m: AddMode) => void
}) {
  const { t } = useTranslation('domains')
  return (
    <SegmentedControl
      value={mode}
      onValueChange={onMode}
      aria-label={t('standalone.modeLabel')}
      className="grid w-full pe-12"
      options={[
        { value: 'app', label: t('standalone.modeApp') },
        { value: 'proxy', label: t('standalone.modeProxy') },
      ]}
    />
  )
}

function BackToGuided({ onBack }: { onBack: () => void }) {
  const { t } = useTranslation('domains')
  return (
    <Button type="button" variant="link" size="sm" onClick={onBack}>
      {t('addWizard.backToWizard')}
    </Button>
  )
}

function AddDomainsModes({
  apps,
  claimedBy,
  initialApp,
  onClose,
  onDirtyChange,
}: {
  apps: AddDomainsApp[]
  claimedBy: ReadonlyMap<string, string>
  initialApp?: string
  onClose: () => void
  onDirtyChange: (dirty: boolean) => void
}) {
  const [mode, setMode] = useState<AddMode>(
    apps.length === 0 && !initialApp ? 'proxy' : 'app',
  )
  const [advanced, setAdvanced] = useState(false)
  const isDemo = useIsDemo()
  if (isDemo) return <DemoSampleDnsCheck />
  const guided = mode === 'app' && !advanced && (apps.length > 0 || initialApp)
  return (
    <>
      {initialApp ? null : <ModeSwitch mode={mode} onMode={setMode} />}
      {guided ? (
        <AddDomainWizard
          apps={initialApp && apps.length === 0 ? [{ name: initialApp }] : apps}
          claimedBy={claimedBy}
          initialApp={initialApp}
          onClose={onClose}
          onAdvanced={() => {
            setAdvanced(true)
          }}
        />
      ) : null}
      {guided ? null : <ServerAddressLine />}
      {mode === 'app' && advanced ? (
        <BackToGuided
          onBack={() => {
            setAdvanced(false)
          }}
        />
      ) : null}
      {guided ? null : mode === 'proxy' ? (
        <StandaloneAddBody onClose={onClose} />
      ) : (
        <AddDomainsBody
          apps={apps}
          claimedBy={claimedBy}
          initialApp={initialApp}
          onClose={onClose}
          onDirtyChange={onDirtyChange}
        />
      )}
    </>
  )
}

export function AddDomainsDialog({
  open,
  onOpenChange,
  apps,
  claimedBy,
  initialApp,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  apps: AddDomainsApp[]
  claimedBy: ReadonlyMap<string, string>
  initialApp?: string
}) {
  const [dirty, setDirty] = useState(false)
  return (
    <ModalShell
      open={open}
      onOpenChange={onOpenChange}
      size="md"
      focusBody
      keepOpenOnOutsidePress={dirty}
    >
      <div className="grid gap-4">
        {open ? (
          <AddDomainsModes
            onDirtyChange={setDirty}
            apps={apps}
            claimedBy={claimedBy}
            initialApp={initialApp}
            onClose={() => {
              onOpenChange(false)
            }}
          />
        ) : null}
      </div>
    </ModalShell>
  )
}
