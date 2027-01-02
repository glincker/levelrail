import { useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useTextFilePick } from '../../hooks/useTextFilePick'
import { ModalFooter } from '@/components/ui/modal-shell'
import {
  ChevronRightGlassIcon,
  CircleCheckGlassIcon,
  PlugGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import { Field, FieldDescription, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Textarea } from '@/components/ui/textarea'
import { Button } from '@/components/ui/button'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { toast } from '@/components/ui/toast'
import { isBorrowedKeyConflict } from '@/lib/apiError'
import { ForceDisconnectDialog } from './ForceDisconnectDialog'
import {
  Collapsible,
  CollapsiblePanel,
  CollapsibleTrigger,
} from '@/components/ui/collapsible'
import { OCI_RE, parseOciConfig, shortOcid } from '@/lib/ociConfig'
import { OracleKeyWizard } from './OracleKeyWizard'
import { OracleSessionForm } from './OracleSessionForm'
import { useCreateOracleApiKeyAccount } from '../../queries/cloudAccounts'
import {
  useDisconnectNodeProvider,
  useSetNodeProviderCredential,
  useTestNodeProvider,
  type SetNodeProviderCredentialInput,
} from '../../queries/nodeProvision'
import type {
  NodeProviderResource,
  NodeProviderTestResult,
} from '../../types/nodeProvision'

const CONFIG_PLACEHOLDER = [
  '[DEFAULT]',
  'user=ocid1.user.oc1...',
  'fingerprint=aa:bb:cc:...',
  'tenancy=ocid1.tenancy.oc1...',
  'region=us-phoenix-1',
  'key_file=~/.oci/oci_api_key.pem',
].join('\n')

// Format examples, not translatable copy.
const FORMAT = {
  tenancy: 'ocid1.tenancy.oc1...',
  user: 'ocid1.user.oc1...',
  fingerprint: 'aa:bb:cc:...',
  region: 'eu-frankfurt-1',
  compartment: 'ocid1.compartment.oc1...',
  subnet: 'ocid1.subnet.oc1...',
} as const

function bad<K extends string>(value: string, re: RegExp, key: K): K | null {
  return value.trim() !== '' && !re.test(value.trim()) ? key : null
}

// The private key is held only in this component state and cleared the moment
// a save succeeds; the API never returns it, so there is nothing to prefill.
export function OracleCredentialForm({
  provider,
  label,
  onSaved,
  requireSubnet = true,
  cloudAccount = false,
}: {
  provider: NodeProviderResource
  label: string
  onSaved: () => void
  // The node provider endpoint needs a subnet to create servers.
  requireSubnet?: boolean
  // Create through the cloud accounts API instead of the node provider one.
  cloudAccount?: boolean
}) {
  const { t } = useTranslation(['nodes', 'nodeOracle'])
  const connected = provider.has_token
  const [configText, setConfigText] = useState('')
  const [keyFile, setKeyFile] = useState('')
  const [editing, setEditing] = useState(false)
  const [advancedOpen, setAdvancedOpen] = useState(false)
  const [tenancy, setTenancy] = useState('')
  const [user, setUser] = useState('')
  const [fingerprint, setFingerprint] = useState('')
  const [privateKey, setPrivateKey] = useState('')
  const [region, setRegion] = useState('')
  const [compartment, setCompartment] = useState('')
  const [compartmentTouched, setCompartmentTouched] = useState(false)
  const [subnet, setSubnet] = useState('')
  const [result, setResult] = useState<NodeProviderTestResult | null>(null)
  const [confirmDisconnect, setConfirmDisconnect] = useState(false)
  const [mode, setMode] = useState<'api_key' | 'session'>('api_key')
  const keyPick = useTextFilePick()
  const configPick = useTextFilePick()
  const fileRef = useRef<HTMLInputElement>(null)
  const configFileRef = useRef<HTMLInputElement>(null)

  const connect = useSetNodeProviderCredential()
  const createAccount = useCreateOracleApiKeyAccount()
  const test = useTestNodeProvider()
  const disconnect = useDisconnectNodeProvider()
  const id = (field: string) => `node-provider-oracle-${field}`

  // The root compartment is the tenancy itself, the usual first choice.
  const effectiveCompartment = compartmentTouched ? compartment : tenancy
  const fields = { tenancy, user, fingerprint, region } as const
  const missing = (Object.keys(fields) as (keyof typeof fields)[]).filter(
    (k) => fields[k].trim() === '',
  )
  const allFour = missing.length === 0
  const errs = {
    tenancy: bad(tenancy, OCI_RE.tenancy, 'nodeOracle:form.errors.tenancy'),
    user: bad(user, OCI_RE.user, 'nodeOracle:form.errors.user'),
    fingerprint: bad(
      fingerprint,
      OCI_RE.fingerprint,
      'nodeOracle:form.errors.fingerprint',
    ),
    region: bad(region, OCI_RE.region, 'nodeOracle:form.errors.region'),
    compartment: bad(
      effectiveCompartment,
      OCI_RE.compartment,
      'nodeOracle:form.errors.compartment',
    ),
    subnet: bad(subnet, OCI_RE.subnet, 'nodeOracle:form.errors.subnet'),
    key:
      privateKey.trim() !== '' && !OCI_RE.key.test(privateKey)
        ? ('nodeOracle:form.errors.key' as const)
        : null,
  }
  const hasErr = Object.values(errs).some(Boolean)
  const detected = allFour && !editing && !errs.tenancy && !errs.region
  const showFields = editing || (configText.trim() !== '' && !allFour)
  const subnetMissing = requireSubnet && subnet.trim() === ''
  const baseReady =
    allFour &&
    privateKey.trim() !== '' &&
    effectiveCompartment.trim() !== '' &&
    !hasErr
  const canSubmit = baseReady && !subnetMissing

  function applyConfig(text: string) {
    setConfigText(text)
    const c = parseOciConfig(text)
    // Only overwrite with what the config actually carries.
    if (c.tenancy) setTenancy(c.tenancy)
    if (c.user) setUser(c.user)
    if (c.fingerprint) setFingerprint(c.fingerprint)
    if (c.region) setRegion(c.region)
    setKeyFile(c.keyFile)
    setEditing(false)
  }

  async function loadConfigFile(file: File | undefined) {
    const text = await configPick.read(file)
    if (configFileRef.current) configFileRef.current.value = ''
    if (text !== null) applyConfig(text)
  }

  function body(): Omit<SetNodeProviderCredentialInput, 'provider'> {
    return {
      method: 'api_key',
      token: '',
      tenancy_ocid: tenancy.trim(),
      user_ocid: user.trim(),
      fingerprint: fingerprint.trim(),
      private_key_pem: privateKey,
      region: region.trim(),
      compartment_ocid: effectiveCompartment.trim(),
      subnet_ocid: subnet.trim(),
    }
  }

  function runTest() {
    setResult(null)
    test.mutate(
      { provider: 'oracle', candidate: body() },
      { onSuccess: setResult },
    )
  }

  function submit(e: React.FormEvent) {
    e.preventDefault()
    if (!canSubmit) return
    if (cloudAccount) {
      const { subnet_ocid, ...rest } = body()
      createAccount.mutate(
        {
          tenancy_ocid: rest.tenancy_ocid ?? '',
          user_ocid: rest.user_ocid ?? '',
          fingerprint: rest.fingerprint ?? '',
          private_key_pem: rest.private_key_pem ?? '',
          region: rest.region ?? '',
          compartment_ocid: rest.compartment_ocid ?? '',
          ...(subnet_ocid ? { subnet_ocid } : {}),
        },
        { onSuccess: afterSave },
      )
      return
    }
    connect.mutate(
      { provider: 'oracle', verify: true, ...body() },
      { onSuccess: afterSave },
    )
  }

  function afterSave() {
    setPrivateKey('')
    toast.add({
      title: t('nodeOracle:form.saved', { provider: label }),
      type: 'success',
    })
    onSaved()
  }

  async function loadKeyFile(file: File | undefined) {
    const text = await keyPick.read(file)
    if (fileRef.current) fileRef.current.value = ''
    if (text !== null) setPrivateKey(text)
  }

  const error = createAccount.isError
    ? createAccount.error.message
    : connect.isError
      ? connect.error.message
      : test.isError
        ? test.error.message
        : disconnect.isError && !isBorrowedKeyConflict(disconnect.error)
          ? disconnect.error.message
          : null

  function afterDisconnect() {
    toast.add({
      title: t('nodeOracle:form.disconnected', { provider: label }),
      type: 'success',
    })
    onSaved()
  }

  const formId = 'oracle-credential-form'
  const modeToggle = (
    <div
      role="group"
      aria-label={t('nodeOracle:session.modeLabel')}
      className="inline-flex w-fit gap-0.5 rounded-lg bg-foreground/6 p-0.5"
    >
      <Button
        type="button"
        size="sm"
        variant={mode === 'api_key' ? 'default' : 'ghost'}
        aria-pressed={mode === 'api_key'}
        onClick={() => setMode('api_key')}
      >
        {t('nodeOracle:session.modeKey')}
      </Button>
      <Button
        type="button"
        size="sm"
        variant={mode === 'session' ? 'default' : 'ghost'}
        aria-pressed={mode === 'session'}
        onClick={() => setMode('session')}
      >
        {t('nodeOracle:session.modeSession')}
      </Button>
    </div>
  )

  if (mode === 'session') {
    return (
      <div className="space-y-4">
        {modeToggle}
        <OracleSessionForm label={label} onSaved={onSaved} />
      </div>
    )
  }

  return (
    <form
      id={formId}
      onSubmit={submit}
      className="space-y-3"
      autoComplete="off"
    >
      {modeToggle}
      <section
        aria-label={t('nodeOracle:form.howTitle')}
        className="rounded-lg border border-foreground/10 bg-foreground/4 p-3"
      >
        <p className="mb-2 text-xs font-medium text-foreground">
          {t('nodeOracle:form.howTitle')}
        </p>
        <ol className="grid gap-2 text-xs text-muted-foreground md:grid-cols-3">
          {(['how1', 'how2', 'how3'] as const).map((k, i) => (
            <li key={k} className="flex min-w-0 items-start gap-2">
              <span
                aria-hidden="true"
                className="grid size-5 shrink-0 place-items-center rounded-full bg-(--glinr-accent-soft) text-xs font-semibold text-(--glinr-accent-fg)"
              >
                {i + 1}
              </span>
              <span className="min-w-0">{t(`nodeOracle:form.${k}`)}</span>
            </li>
          ))}
        </ol>
      </section>
      <div className="grid gap-3 md:grid-cols-2">
        <Field>
          <div className="flex items-center justify-between gap-2">
            <FieldLabel htmlFor={id('config')}>
              {t('nodeOracle:form.configTitle')}
            </FieldLabel>
            <Button
              type="button"
              variant="outline"
              size="sm"
              onClick={() => configFileRef.current?.click()}
            >
              {t('nodeOracle:form.configFile')}
            </Button>
            <input
              ref={configFileRef}
              type="file"
              className="sr-only"
              tabIndex={-1}
              aria-label={t('nodeOracle:form.configFile')}
              onChange={(e) => void loadConfigFile(e.target.files?.[0])}
            />
          </div>
          <Textarea
            id={id('config')}
            value={configText}
            onChange={(e) => applyConfig(e.target.value)}
            rows={5}
            spellCheck={false}
            placeholder={CONFIG_PLACEHOLDER}
            className="min-h-32 font-mono text-xs break-all"
          />
          {configPick.error ? (
            <p role="alert" className="text-xs text-destructive">
              {configPick.error}
            </p>
          ) : null}
          {!showFields && configText.trim() === '' ? (
            <FieldDescription>
              {t('nodeOracle:form.configHelp')}
            </FieldDescription>
          ) : null}
        </Field>
        <Field>
          <div className="flex items-center justify-between gap-2">
            <FieldLabel htmlFor={id('key')}>
              {t('nodeOracle:form.key')}
            </FieldLabel>
            <Button
              type="button"
              variant="outline"
              size="sm"
              onClick={() => fileRef.current?.click()}
            >
              {t('nodeOracle:form.keyFile')}
            </Button>
            <input
              ref={fileRef}
              type="file"
              accept=".pem,.key,text/plain"
              className="sr-only"
              tabIndex={-1}
              aria-label={t('nodeOracle:form.keyFile')}
              onChange={(e) => void loadKeyFile(e.target.files?.[0])}
            />
          </div>
          <Textarea
            id={id('key')}
            autoComplete="off"
            value={privateKey}
            onChange={(e) => setPrivateKey(e.target.value)}
            rows={5}
            spellCheck={false}
            aria-invalid={errs.key ? true : undefined}
            placeholder={
              connected
                ? t('nodeOracle:form.keyStored')
                : '-----BEGIN PRIVATE KEY-----'
            }
            className="min-h-32 font-mono text-xs break-all"
          />
          {keyPick.error ? (
            <p role="alert" className="text-xs text-destructive">
              {keyPick.error}
            </p>
          ) : null}
          <FieldDescription>
            {errs.key
              ? t(errs.key)
              : keyFile
                ? t('nodeOracle:form.keyFromConfig', { path: keyFile })
                : connected
                  ? t('nodeOracle:form.keyStoredHelp')
                  : t('nodeOracle:form.keyHelp')}
          </FieldDescription>
        </Field>
      </div>

      {showFields ? (
        <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
          {(
            [
              ['tenancy', tenancy, setTenancy],
              ['user', user, setUser],
              ['fingerprint', fingerprint, setFingerprint],
              ['region', region, setRegion],
            ] as const
          ).map(([key, value, set]) => (
            <Field key={key}>
              <FieldLabel htmlFor={id(key)}>
                {t(`nodeOracle:form.${key}`)}
              </FieldLabel>
              <Input
                id={id(key)}
                value={value}
                onChange={(e) => set(e.target.value)}
                placeholder={FORMAT[key]}
                aria-invalid={errs[key] ? true : undefined}
                aria-describedby={errs[key] ? id(`${key}-err`) : undefined}
                className="font-mono text-xs"
                spellCheck={false}
              />
              {errs[key] ? (
                <FieldDescription
                  id={id(`${key}-err`)}
                  className="text-destructive"
                >
                  {t(errs[key])}
                </FieldDescription>
              ) : null}
            </Field>
          ))}
        </div>
      ) : null}

      {detected ? (
        <div
          role="status"
          className="flex flex-wrap items-center gap-2 rounded-lg border border-border bg-muted/30 px-3 py-2 text-sm"
        >
          <CircleCheckGlassIcon
            className="text-tone-success"
            size="1.4em"
            aria-hidden="true"
          />
          <span className="text-tone-success">
            {t('nodeOracle:form.detected', {
              tenancy: shortOcid(tenancy),
              region: region.trim(),
            })}
          </span>
          <Button
            type="button"
            variant="ghost"
            size="sm"
            className="ml-auto"
            onClick={() => setEditing(true)}
          >
            {t('nodeOracle:form.edit')}
          </Button>
        </div>
      ) : editing || missing.length > 0 ? (
        <p className="text-xs text-muted-foreground">
          {configText.trim() !== '' && missing.length > 0
            ? t('nodeOracle:form.missing', {
                fields: missing
                  .map((f) => t(`nodeOracle:form.${f}`))
                  .join(', '),
              })
            : t('nodeOracle:form.manualHelp')}
          {editing && allFour ? (
            <Button
              type="button"
              variant="ghost"
              size="sm"
              className="ml-2"
              onClick={() => setEditing(false)}
            >
              {t('nodeOracle:form.done')}
            </Button>
          ) : null}
        </p>
      ) : null}

      <Collapsible
        open={advancedOpen}
        onOpenChange={setAdvancedOpen}
        className="rounded-lg border border-border bg-muted/30 p-3"
      >
        <CollapsibleTrigger className="flex items-center gap-2 text-sm font-medium">
          <ChevronRightGlassIcon
            size="1.4em"
            aria-hidden="true"
            className={
              advancedOpen
                ? 'rotate-90 transition-transform motion-reduce:transition-none'
                : 'transition-transform motion-reduce:transition-none'
            }
          />
          {t('nodeOracle:form.advanced')}
          <span className="text-xs font-normal text-muted-foreground">
            {requireSubnet
              ? t('nodeOracle:form.advancedHintServers')
              : t('nodeOracle:form.advancedHint')}
          </span>
        </CollapsibleTrigger>
        <CollapsiblePanel className="space-y-3 pt-3">
          <div className="grid gap-3 sm:grid-cols-2">
            <Field>
              <FieldLabel htmlFor={id('compartment')}>
                {t('nodeOracle:form.compartment')}
              </FieldLabel>
              <Input
                id={id('compartment')}
                value={effectiveCompartment}
                onChange={(e) => {
                  setCompartmentTouched(true)
                  setCompartment(e.target.value)
                }}
                placeholder={FORMAT.compartment}
                aria-invalid={errs.compartment ? true : undefined}
                className="font-mono text-xs"
                spellCheck={false}
              />
              <FieldDescription>
                {errs.compartment
                  ? t(errs.compartment)
                  : t('nodeOracle:form.compartmentHelp')}
              </FieldDescription>
            </Field>
            <Field>
              <FieldLabel htmlFor={id('subnet')}>
                {t('nodeOracle:form.subnet')}
              </FieldLabel>
              <Input
                id={id('subnet')}
                value={subnet}
                onChange={(e) => setSubnet(e.target.value)}
                placeholder={FORMAT.subnet}
                aria-invalid={errs.subnet ? true : undefined}
                className="font-mono text-xs"
                spellCheck={false}
              />
              <FieldDescription>
                {errs.subnet
                  ? t(errs.subnet)
                  : requireSubnet
                    ? t('nodeOracle:form.subnetHelp')
                    : t('nodeOracle:form.subnetOptional')}
              </FieldDescription>
            </Field>
          </div>
          <OracleKeyWizard
            connected={connected}
            onUseKey={(pem, fp) => {
              setPrivateKey(pem)
              setFingerprint(fp)
            }}
          />
        </CollapsiblePanel>
      </Collapsible>

      <p className="text-xs text-muted-foreground">
        <span className="font-medium text-foreground">
          {t('nodeOracle:form.permissionsTitle')}:
        </span>{' '}
        {t('nodeOracle:form.permissions')}
      </p>

      {result ? (
        <Alert variant={result.ok ? 'default' : 'destructive'}>
          {result.ok ? (
            <CircleCheckGlassIcon className="text-tone-success" size="1.4em" />
          ) : (
            <TriangleAlertGlassIcon
              className="text-tone-warning"
              size="1.7em"
            />
          )}
          <AlertDescription>{result.message}</AlertDescription>
        </Alert>
      ) : null}
      {error ? (
        <Alert variant="destructive">
          <TriangleAlertGlassIcon className="text-tone-warning" size="1.7em" />
          <AlertDescription>{error}</AlertDescription>
        </Alert>
      ) : null}

      {baseReady && subnetMissing ? (
        <p className="text-xs text-muted-foreground">
          {t('nodeOracle:form.subnetNeeded')}
        </p>
      ) : null}

      <ModalFooter>
        <Button
          type="submit"
          form={formId}
          disabled={!canSubmit || connect.isPending || createAccount.isPending}
        >
          {connect.isPending || createAccount.isPending
            ? t('nodeOracle:form.saving')
            : t('nodeOracle:form.testAndConnect')}
        </Button>
        {cloudAccount ? null : (
          <Button
            type="button"
            variant="outline"
            disabled={!canSubmit || test.isPending}
            onClick={runTest}
          >
            <PlugGlassIcon size="1.4em" aria-hidden="true" />
            {test.isPending
              ? t('nodeOracle:form.testing')
              : t('nodeOracle:form.test')}
          </Button>
        )}
        {connected && !cloudAccount ? (
          <Button
            type="button"
            variant="ghost"
            disabled={test.isPending}
            onClick={() => {
              setResult(null)
              test.mutate({ provider: 'oracle' }, { onSuccess: setResult })
            }}
          >
            {t('nodeOracle:form.testStored')}
          </Button>
        ) : null}
        {connected && !cloudAccount ? (
          <Button
            type="button"
            variant="ghost"
            className="ml-auto text-destructive"
            disabled={disconnect.isPending}
            onClick={() => {
              if (!confirmDisconnect) {
                setConfirmDisconnect(true)
                return
              }
              disconnect.mutate(
                { provider: 'oracle' },
                { onSuccess: afterDisconnect },
              )
            }}
          >
            {confirmDisconnect
              ? t('nodeOracle:form.confirmDisconnect')
              : t('nodeOracle:form.disconnect')}
          </Button>
        ) : null}
      </ModalFooter>
      <ForceDisconnectDialog
        disconnect={disconnect}
        provider="oracle"
        label={label}
        onClose={() => setConfirmDisconnect(false)}
        onDone={afterDisconnect}
      />
    </form>
  )
}
