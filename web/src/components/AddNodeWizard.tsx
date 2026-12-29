import { useBudgetGuidance } from '../hooks/useBudgetGuidance'
import { LiftCheck } from '@/components/ui/lift-check'
import {
  Suspense,
  lazy,
  useCallback,
  useContext,
  useEffect,
  useRef,
  useState,
  type ReactNode,
} from 'react'
import { useTranslation } from 'react-i18next'
import { useCreateGate } from '@/components/providerHub/useCreateGate'
import { ApiError } from '../lib/apiError'
import { Link, useNavigate } from '@tanstack/react-router'
import { PlusGlassIcon, TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { optionCardClass } from '@/components/ui/option-card'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Checkbox } from '@/components/ui/checkbox'
import { Field, FieldDescription, FieldLabel } from '@/components/ui/field'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { SkeletonList } from './kit/Skeleton'
import { AddNodeMethodList } from './addNode/AddNodeMethodList'
import {
  StepHeader,
  WizardShell,
  useFocusStepTitle,
  type WizardPhase,
} from './addNode/WizardShell'
import {
  MapReturnContext,
  readReturnPath,
  returnTarget,
} from './addNode/mapReturn'
import { WizardStepFooter } from './kit/WizardStepFooter'
import { splitOracleSizes } from '../lib/oracleProvision'
import { isProviderConnected } from '../lib/providerConnectionState'
import { useMarketplace } from '../queries/pluginMarketplace'
import { usePluginAction, usePlugins } from '../queries/plugins'
import {
  pluginProviderEntries,
  withProviderCatalog,
} from '@/lib/nodeProviders/registry'
import { isBrandIconName } from '@/components/BrandIcon'
import {
  useProviderCatalog,
  useRefreshProviders,
} from '../queries/providerCatalog'
import { nodeProviderBrand } from '../lib/providerBrands'
import {
  ProvisionProgress,
  StepShell,
  BootstrapScriptSelect,
  BootstrapScriptSummary,
} from './AddNodeWizardSteps'
import { CloudPriceRow } from './nodes/CloudBilling'
import {
  useCreateNodeProvision,
  useNodeProviderRegions,
  useNodeProviderSizes,
  useNodeProviders,
  useNodeProvision,
} from '../queries/nodeProvision'
import {
  nodeProviderEntry,
  type NodeProviderId,
} from '@/lib/nodeProviders/registry'

// Nothing below shows on the first step, so it loads on demand.
const BudgetGuidance = lazy(() =>
  import('./nodeProviders/BudgetGuidance').then((m) => ({
    default: m.BudgetGuidance,
  })),
)
const BudgetRefusal = lazy(() =>
  import('./nodeProviders/BudgetGuidance').then((m) => ({
    default: m.BudgetRefusal,
  })),
)
const AddNodeDone = lazy(() =>
  import('./addNode/AddNodeDone').then((m) => ({ default: m.AddNodeDone })),
)
const OracleFlexSizes = lazy(() =>
  import('./addNode/OracleFlexSizes').then((m) => ({
    default: m.OracleFlexSizes,
  })),
)
const OracleGuardNotice = lazy(() =>
  import('./addNode/OracleGuardNotice').then((m) => ({
    default: m.OracleGuardNotice,
  })),
)
const ManualEnrollFields = lazy(() =>
  import('./AddNodeDialog').then((m) => ({ default: m.ManualEnrollFields })),
)
const SSHEnrollFields = lazy(() =>
  import('./AddNodeWizardSSH').then((m) => ({ default: m.SSHEnrollFields })),
)

// The step title effect runs before a lazy step exists, so focus once it mounts.
function FocusTitleOnLoad({ active }: { active: boolean }) {
  useEffect(() => {
    if (!active) return
    document
      .querySelector<HTMLElement>('[data-slot="wizard-step-title"]')
      ?.focus()
  }, [active])
  return null
}

function LazyStep({
  focus,
  children,
}: {
  focus: boolean
  children: ReactNode
}) {
  return (
    <Suspense fallback={<SkeletonList rows={3} />}>
      {children}
      <FocusTitleOnLoad active={focus} />
    </Suspense>
  )
}

// The server cap and price cap 409s carry no code, only these messages.
const SERVER_LIMIT_REFUSAL = /^(provision limit reached|size price )/

export type ProviderId = NodeProviderId
type Step =
  | 'method'
  | 'region'
  | 'size'
  | 'details'
  | 'confirm'
  | 'progress'
  | 'manual'
  | 'ssh'

// Suggests a node name from the provider and region already picked by
// this point in the wizard, e.g. "hetzner-fsn1". Always starts with the
// provider id (a fixed lowercase word), so the result always satisfies
// the name field's own ^[a-z][a-z0-9-]*$ pattern below.
function nodeNameFrom(provider: string, region: string): string {
  return `${provider}-${region}`
    .toLowerCase()
    .replace(/[^a-z0-9-]+/g, '-')
    .replace(/^-+|-+$/g, '')
}

// A wizard, not a single dialog, for this one flow only: creating a real
// cloud VM genuinely has sequential steps (provider, region, size, name,
// confirm, live progress) that a single screen can't collapse the way
// AddNodeDialog's own manual join-token flow does. "I already have a
// server" reuses that exact flow (ManualEnrollFields) as a step here
// instead of a second implementation of it.
export interface AddNodeWizardProps {
  /** SSH and custom skip step 1; a provider skips to its regions unless `highlight` is set. */
  preselect?: ProviderId | 'custom' | 'ssh'
  /** Opens step 1 with the preselected provider's tile chosen (only when it is connected). */
  highlight?: boolean
  /** Controlled open state; omit both to keep the built-in trigger. */
  open?: boolean
  onOpenChange?: (open: boolean) => void
  /** Shows the Build machine tile; the caller closes the wizard and opens its builder flow. */
  onBuildMachine?: () => void
  /** Starts with the build role chosen. */
  builds?: boolean
  /** Trigger text, defaults to "Add server". */
  triggerLabel?: string
  /** Opens at SSH enrollment with this machine filled in. */
  sshHost?: string
  sshName?: string
}

export function AddNodeWizard({
  preselect,
  highlight = false,
  open: openProp,
  onOpenChange,
  onBuildMachine,
  builds = false,
  triggerLabel,
  sshHost,
  sshName,
}: AddNodeWizardProps = {}) {
  const { t } = useTranslation('nodes')
  const [innerOpen, setInnerOpen] = useState(false)
  const controlled = openProp !== undefined
  const open = controlled ? openProp : innerOpen
  const setOpen = (next: boolean) => {
    if (!controlled) setInnerOpen(next)
    onOpenChange?.(next)
  }
  const navigate = useNavigate()
  const [tokenShown, setTokenShown] = useState(false)
  const back = open ? readReturnPath() : undefined
  const arriving = useRef<string | undefined>(undefined)
  const arrive = useCallback((server: string) => {
    arriving.current = server
  }, [])
  const leave = () => {
    arriving.current = undefined
    setOpen(false)
  }
  const close = () => {
    const server = arriving.current
    leave()
    if (back) void navigate(returnTarget(back, server))
  }
  const map = back ? { arrive, leave } : null
  return (
    <>
      {controlled ? null : (
        <Button size="sm" onClick={() => setOpen(true)}>
          <PlusGlassIcon size="1.4em" />
          {triggerLabel ?? t('list.addServer')}
        </Button>
      )}
      <ModalShell
        open={open}
        onOpenChange={(next) => (next ? setOpen(true) : close())}
        size="xl"
        keepOpenOnOutsidePress={tokenShown}
        title={t('wizard.title')}
      >
        <MapReturnContext value={map}>
          <WizardBody
            key={open ? 'open' : 'closed'}
            preselect={preselect}
            highlight={highlight}
            builds={builds}
            sshHost={sshHost}
            sshName={sshName}
            onBuildMachine={onBuildMachine}
            onClose={close}
            onLeave={leave}
            onTokenShown={setTokenShown}
          />
        </MapReturnContext>
      </ModalShell>
    </>
  )
}

function WizardBody({
  onClose,
  onLeave,
  preselect,
  highlight,
  builds,
  sshHost,
  sshName,
  onBuildMachine,
  onTokenShown,
}: {
  onTokenShown: (shown: boolean) => void
  onClose: () => void
  onLeave: () => void
  preselect?: ProviderId | 'custom' | 'ssh'
  highlight: boolean
  builds: boolean
  sshHost?: string
  sshName?: string
  onBuildMachine?: () => void
}) {
  const { t } = useTranslation('nodes')
  const { t: tx } = useTranslation('extensions')
  const navigate = useNavigate()
  const map = useContext(MapReturnContext)
  const [step, setStep] = useState<Step>(
    sshHost || preselect === 'ssh'
      ? 'ssh'
      : preselect === 'custom'
        ? 'manual'
        : preselect && !highlight
          ? 'region'
          : 'method',
  )
  const [initialStep] = useState(step)
  const [picked, setPicked] = useState<string | null>(null)
  const [provider, setProvider] = useState<string | null>(
    preselect && preselect !== 'custom' && preselect !== 'ssh' && !highlight
      ? preselect
      : null,
  )
  const [region, setRegion] = useState('')
  const [size, setSize] = useState('')
  const [name, setName] = useState('')
  const [role, setRole] = useState<'general' | 'build'>(
    builds ? 'build' : 'general',
  )
  const [allowSSHInbound, setAllowSSHInbound] = useState(false)
  const [scriptId, setScriptId] = useState('')
  const [controlPlaneAddr, setControlPlaneAddr] = useState(
    () => `${window.location.hostname}:9443`,
  )
  const [provisionId, setProvisionId] = useState<string | null>(null)
  useFocusStepTitle(step)

  const providers = useNodeProviders()
  const installedPlugins = usePlugins()
  const catalog = useMarketplace()
  const enablePlugin = usePluginAction('enable')
  const providerCatalog = useProviderCatalog()
  const refreshProviders = useRefreshProviders()
  const pluginProviders = withProviderCatalog(
    pluginProviderEntries(
      installedPlugins.data,
      catalog.data?.entries,
      nodeProviderBrand,
    ),
    providerCatalog.data ?? [],
    (slug) => (isBrandIconName(slug) ? slug : ''),
  )
  const regions = useNodeProviderRegions(provider ?? '', step === 'region')
  const sizes = useNodeProviderSizes(provider ?? '', region, step === 'size')
  const createProvision = useCreateNodeProvision()
  // Only Oracle has Flex ids; every other provider lists as fixed sizes.
  const oracleSplit =
    provider === 'oracle'
      ? splitOracleSizes(sizes.data ?? [])
      : { fixed: sizes.data ?? [], flex: [] }
  const guidance = useBudgetGuidance(
    provider,
    (sizes.data ?? []).find((x) => x.id === size),
  )
  const provision = useNodeProvision(step === 'progress' ? provisionId : null)

  const connectedSet = new Set(
    (providers.data ?? []).filter(isProviderConnected).map((x) => x.provider),
  )
  // A highlighted provider only counts once it is known to be connected, else SSH stays chosen.
  const highlighted: string =
    highlight &&
    preselect &&
    preselect !== 'custom' &&
    connectedSet.has(preselect)
      ? preselect
      : 'ssh'
  // A built in id, a connected plugin provider id, or an own machine method.
  const choice: string = picked ?? highlighted
  const isCloud = choice !== 'ssh' && choice !== 'command'
  const gate = useCreateGate(choice, isCloud && connectedSet.has(choice))
  const canContinue =
    choice === 'ssh' ||
    choice === 'command' ||
    (connectedSet.has(choice) && !gate.blocked)

  const pluginOf = (id: string) => pluginProviders.find((p) => p.id === id)

  const phase: WizardPhase =
    step === 'method'
      ? 'choose'
      : step === 'confirm'
        ? 'review'
        : step === 'progress' || step === 'ssh' || step === 'manual'
          ? 'connect'
          : 'prepare'
  const chosenBrand =
    step === 'ssh'
      ? 'linux'
      : step === 'manual'
        ? 'docker'
        : choice === 'ssh'
          ? 'linux'
          : choice === 'command'
            ? 'docker'
            : (pluginOf(provider ?? choice)?.brand ??
              nodeProviderBrand(provider ?? choice))

  return (
    <WizardShell
      title={null}
      phase={phase}
      brand={chosenBrand}
      skipped={
        choice === 'ssh' || choice === 'command' ? ['prepare', 'review'] : []
      }
    >
      {renderStep()}
    </WizardShell>
  )

  function renderStep() {
    if (step === 'manual') {
      return (
        <LazyStep focus={step !== initialStep}>
          <ManualEnrollFields
            onTokenShown={onTokenShown}
            inShell
            onDone={onClose}
            onBack={() => setStep('method')}
          />
        </LazyStep>
      )
    }

    if (step === 'ssh') {
      return (
        <LazyStep focus={step !== initialStep}>
          <SSHEnrollFields
            initialHost={sshHost}
            initialName={sshName}
            onDone={onClose}
            onBack={() => setStep('method')}
          />
        </LazyStep>
      )
    }

    if (step === 'method') {
      return (
        <>
          <StepHeader
            title={t('wizard.step1Title')}
            description={t('wizard.step1Description')}
          />
          <AddNodeMethodList
            connected={connectedSet}
            loading={providers.isLoading}
            choice={choice}
            onChoose={setPicked}
            onBuildMachine={
              onBuildMachine
                ? () => {
                    onLeave()
                    onBuildMachine()
                  }
                : undefined
            }
            onKubernetes={() => {
              onLeave()
              void navigate({ to: '/clusters' })
            }}
            pluginProviders={pluginProviders}
            onChoosePlugin={setPicked}
            onEnablePlugin={(id) => enablePlugin.mutate(id)}
            onPluginInstalled={() => void refreshProviders()}
          />
          {gate.blocked ? (
            <p role="status" className="text-xs text-tone-warning">
              {tx('capabilities.addBlocked')}{' '}
              <Link
                to="/hubs/provider/$providerId"
                params={{ providerId: choice }}
                hash="hub-capabilities"
                onClick={onLeave}
                className="underline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
              >
                {tx('capabilities.fix')}
              </Link>
            </p>
          ) : null}
          <ModalFooter>
            <WizardStepFooter
              canContinue={canContinue}
              onContinue={() => {
                if (choice === 'ssh') setStep('ssh')
                else if (choice === 'command') setStep('manual')
                else {
                  setProvider(choice)
                  setStep('region')
                }
              }}
              reasonId="add-node-method-reason"
            />
          </ModalFooter>
        </>
      )
    }

    if (step === 'region') {
      return (
        <StepShell
          title={t('wizard.cloud.chooseRegion')}
          onBack={() => setStep('method')}
          onContinue={() => setStep('size')}
          continueDisabled={!region}
          continueReason={t('wizard.cloud.regionRequired')}
        >
          {regions.isLoading ? (
            <SkeletonList rows={3} />
          ) : regions.isError ? (
            <Alert variant="destructive">
              <TriangleAlertGlassIcon
                className="text-destructive"
                size="1.7em"
              />
              <AlertDescription>
                {regions.error.message}
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  className="mt-2"
                  onClick={() => void regions.refetch()}
                >
                  {t('actions.retry', { ns: 'common' })}
                </Button>
              </AlertDescription>
            </Alert>
          ) : (
            <Select value={region} onValueChange={(v) => setRegion(v ?? '')}>
              <SelectTrigger
                className="w-full"
                aria-label={t('wizard.cloud.chooseRegion')}
              >
                <SelectValue placeholder={t('wizard.cloud.selectRegion')} />
              </SelectTrigger>
              <SelectContent>
                {(regions.data ?? []).map((r) => (
                  <SelectItem key={r.id} value={r.id}>
                    {r.name}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          )}
        </StepShell>
      )
    }

    if (step === 'size') {
      return (
        <StepShell
          title={t('wizard.cloud.chooseSize')}
          onBack={() => setStep('region')}
          onContinue={() => {
            if (!name && provider) {
              setName(nodeNameFrom(provider, region))
            }
            setStep('details')
          }}
          continueDisabled={!size}
          continueReason={t('wizard.cloud.sizeRequired')}
        >
          {sizes.isLoading ? (
            <SkeletonList rows={3} />
          ) : sizes.isError ? (
            <Alert variant="destructive">
              <TriangleAlertGlassIcon
                className="text-destructive"
                size="1.7em"
              />
              <AlertDescription>
                {sizes.error.message}
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  className="mt-2"
                  onClick={() => void sizes.refetch()}
                >
                  {t('actions.retry', { ns: 'common' })}
                </Button>
              </AlertDescription>
            </Alert>
          ) : (
            <div className="space-y-2">
              {provider === 'oracle' ? (
                <p className="text-xs text-muted-foreground">
                  {t('oracle.sizes.priceNote')}
                </p>
              ) : null}
              {oracleSplit.fixed.map((s) => (
                <button
                  key={s.id}
                  type="button"
                  onClick={() => setSize(s.id)}
                  aria-pressed={size === s.id}
                  data-selected={size === s.id}
                  className={optionCardClass(
                    size === s.id,
                    'flex w-full items-center justify-between p-3 pr-9 text-sm',
                  )}
                >
                  {size === s.id ? <LiftCheck /> : null}
                  <span>
                    {s.name} &middot; {s.vcpus} vCPU &middot;{' '}
                    {(s.memory_mb / 1024).toFixed(0)} GB RAM &middot;{' '}
                    {s.disk_gb} GB disk
                  </span>
                  {s.price_monthly ? (
                    <span className="shrink-0 text-muted-foreground">
                      {s.currency === 'USD' ? '$' : ''}
                      {s.price_monthly}
                      {s.currency && s.currency !== 'USD'
                        ? ` ${s.currency}`
                        : ''}
                      {t('wizard.cloud.perMonth')}
                    </span>
                  ) : (
                    <span className="shrink-0 text-xs text-muted-foreground">
                      {t('wizard.cloud.pricingVaries')}
                    </span>
                  )}
                </button>
              ))}
              {provider === 'oracle' ? (
                <Suspense fallback={<SkeletonList rows={2} />}>
                  <OracleFlexSizes
                    shapes={oracleSplit.flex}
                    value={size}
                    onChange={setSize}
                  />
                </Suspense>
              ) : null}
            </div>
          )}
        </StepShell>
      )
    }

    if (step === 'details') {
      return (
        <StepShell
          title={t('wizard.cloud.nameAndRole')}
          onBack={() => setStep('size')}
          onContinue={() => setStep('confirm')}
          continueDisabled={!/^[a-z][a-z0-9-]*$/.test(name)}
          continueReason={t('wizard.cloud.nameRule')}
        >
          <Field>
            <FieldLabel htmlFor="node-provision-name">
              {t('wizard.cloud.name')}
            </FieldLabel>
            <Input
              id="node-provision-name"
              value={name}
              onChange={(e) => setName(e.target.value)}
              placeholder="web-1"
              className="font-mono text-xs"
            />
            <FieldDescription>{t('wizard.cloud.nameHint')}</FieldDescription>
          </Field>
          <Field>
            <FieldLabel htmlFor="node-provision-role">
              {t('wizard.cloud.role')}
            </FieldLabel>
            <Select
              value={role}
              onValueChange={(v) =>
                setRole((v as 'general' | 'build') ?? 'general')
              }
            >
              <SelectTrigger id="node-provision-role" className="w-full">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="general">
                  {t('wizard.cloud.roleGeneral')}
                </SelectItem>
                <SelectItem value="build">
                  {t('wizard.cloud.roleBuild')}
                </SelectItem>
              </SelectContent>
            </Select>
          </Field>
          <Field>
            <FieldLabel htmlFor="node-provision-cp-addr">
              {t('wizard.cloud.controlPlane')}
            </FieldLabel>
            <Input
              id="node-provision-cp-addr"
              value={controlPlaneAddr}
              onChange={(e) => setControlPlaneAddr(e.target.value)}
              className="font-mono text-xs"
            />
            <FieldDescription>
              {t('wizard.cloud.controlPlaneHint')}
            </FieldDescription>
          </Field>
          <BootstrapScriptSelect value={scriptId} onChange={setScriptId} />
          {provider === 'aws' ? (
            <div className="flex items-center gap-2">
              <Checkbox
                id="node-provision-aws-ssh"
                checked={allowSSHInbound}
                onCheckedChange={(v) => setAllowSSHInbound(v === true)}
              />
              <FieldLabel
                htmlFor="node-provision-aws-ssh"
                className="font-normal"
              >
                {t('wizard.cloud.allowSshInbound')}
              </FieldLabel>
            </div>
          ) : null}
        </StepShell>
      )
    }

    if (step === 'confirm') {
      return (
        <StepShell
          title={t('wizard.cloud.confirm')}
          onBack={() => setStep('details')}
          onContinue={() => {
            if (!provider) return
            createProvision.mutate(
              {
                provider,
                region,
                size,
                name,
                role,
                control_plane_addr: controlPlaneAddr,
                ...(provider === 'aws'
                  ? { allow_ssh_inbound: allowSSHInbound }
                  : {}),
                ...(scriptId ? { bootstrap_script_id: scriptId } : {}),
              },
              {
                onSuccess: (created) => {
                  setProvisionId(created.id)
                  map?.arrive(name)
                  setStep('progress')
                },
              },
            )
          }}
          continueLabel={
            createProvision.isPending
              ? t('wizard.cloud.creating')
              : t('wizard.cloud.create')
          }
          continueDisabled={createProvision.isPending || guidance.blocked}
        >
          <Suspense fallback={null}>
            <BudgetGuidance g={guidance} />
          </Suspense>
          <dl className="grid grid-cols-2 gap-y-2 text-sm">
            <dt className="text-muted-foreground">
              {t('wizard.cloud.summaryProvider')}
            </dt>
            <dd>
              {provider
                ? (nodeProviderEntry(provider)?.label ??
                  pluginOf(provider)?.label ??
                  provider)
                : '-'}
            </dd>
            <dt className="text-muted-foreground">
              {t('wizard.cloud.summaryRegion')}
            </dt>
            <dd>{region}</dd>
            <dt className="text-muted-foreground">
              {t('wizard.cloud.summarySize')}
            </dt>
            <dd>{size}</dd>
            <CloudPriceRow size={sizes.data?.find((x) => x.id === size)} />
            <dt className="text-muted-foreground">
              {t('wizard.cloud.summaryName')}
            </dt>
            <dd className="break-all font-mono">{name}</dd>
            <dt className="text-muted-foreground">
              {t('wizard.cloud.summaryRole')}
            </dt>
            <dd className="capitalize">{role}</dd>
            <BootstrapScriptSummary id={scriptId} />
            {provider === 'aws' ? (
              <>
                <dt className="text-muted-foreground">
                  {t('wizard.cloud.sshInbound')}
                </dt>
                <dd>
                  {allowSSHInbound
                    ? t('wizard.cloud.sshAllowed')
                    : t('wizard.cloud.sshOff')}
                </dd>
              </>
            ) : null}
          </dl>
          <Suspense fallback={<SkeletonList rows={1} />}>
            {createProvision.error instanceof ApiError &&
            createProvision.error.code?.startsWith('budget_') &&
            provider ? (
              <BudgetRefusal
                message={createProvision.error.message}
                providerId={provider}
                onNavigate={onLeave}
              />
            ) : createProvision.isError &&
              provider === 'oracle' &&
              createProvision.error instanceof ApiError &&
              createProvision.error.status === 409 ? (
              <OracleGuardNotice message={createProvision.error.message} />
            ) : createProvision.isError ? (
              <Alert variant="destructive">
                <TriangleAlertGlassIcon
                  className="text-destructive"
                  size="1.7em"
                />
                <AlertDescription>
                  {createProvision.error instanceof ApiError &&
                  createProvision.error.status === 409 &&
                  SERVER_LIMIT_REFUSAL.test(createProvision.error.message) ? (
                    <>
                      <span className="block font-medium">
                        {t('provisionGuard.title')}
                      </span>
                      <span className="block">
                        {t('provisionGuard.body', {
                          reason: createProvision.error.message,
                        })}
                      </span>
                      <span className="block text-muted-foreground">
                        {t('provisionGuard.hint')}
                      </span>
                    </>
                  ) : (
                    createProvision.error.message
                  )}
                </AlertDescription>
              </Alert>
            ) : null}
          </Suspense>
        </StepShell>
      )
    }

    // step === 'progress'
    const status = provision.data?.status
    return (
      <>
        <StepHeader
          title={t('wizard.cloud.creatingNode')}
          description={t('wizard.cloud.creatingNodeBody')}
        />
        <ProvisionProgress
          status={status}
          failureReason={provision.data?.failure_reason}
        />
        <ModalFooter>
          {status === 'ready' ? (
            <Suspense fallback={null}>
              <AddNodeDone nodeId={provision.data?.node_id} onClose={onClose} />
            </Suspense>
          ) : status === 'failed' ? (
            <>
              <Button
                type="button"
                variant="ghost"
                onClick={() => setStep('method')}
              >
                {t('wizard.cloud.startOver')}
              </Button>
              <Button type="button" onClick={() => setStep('confirm')}>
                {t('wizard.cloud.reviewRetry')}
              </Button>
            </>
          ) : (
            <Button type="button" variant="outline" onClick={onClose}>
              {t('wizard.cloud.closeKeepsProvisioning')}
            </Button>
          )}
        </ModalFooter>
      </>
    )
  }
}
