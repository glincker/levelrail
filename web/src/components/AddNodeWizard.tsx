import { LiftCheck } from '@/components/ui/lift-check'
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ApiError } from '../lib/apiError'
import { useNavigate } from '@tanstack/react-router'
import { PlusGlassIcon, TriangleAlertGlassIcon } from '@thesvg/ui-react'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from '@/components/ui/dialog'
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
import { ManualEnrollFields } from './AddNodeDialog'
import { SSHEnrollFields } from './AddNodeWizardSSH'
import {
  AddNodeMethodList,
  type MethodChoice,
} from './addNode/AddNodeMethodList'
import { WizardShell, type WizardPhase } from './addNode/WizardShell'
import { WizardStepFooter } from './kit/WizardStepFooter'
import { nodeProviderBrand } from '../lib/providerBrands'
import { OracleFlexSizes } from './addNode/OracleFlexSizes'
import { OracleGuardNotice } from './addNode/OracleGuardNotice'
import { splitOracleSizes } from '../lib/oracleProvision'
import { isProviderConnected } from '../lib/providerConnectionState'
import { ProvisionProgress, StepShell } from './AddNodeWizardSteps'
import {
  useCreateNodeProvision,
  useNodeProviderRegions,
  useNodeProviderSizes,
  useNodeProviders,
  useNodeProvision,
} from '../queries/nodeProvision'
import { labelOf } from '@/lib/labelOf'

export type ProviderId =
  'hetzner' | 'vultr' | 'digitalocean' | 'aws' | 'azure' | 'gcp' | 'oracle'
type Step =
  | 'method'
  | 'region'
  | 'size'
  | 'details'
  | 'confirm'
  | 'progress'
  | 'manual'
  | 'ssh'

const PROVIDER_LABELS: Record<ProviderId, string> = {
  hetzner: 'Hetzner',
  vultr: 'Vultr',
  digitalocean: 'DigitalOcean',
  aws: 'AWS',
  azure: 'Azure',
  gcp: 'Google Cloud',
  oracle: 'Oracle Cloud',
}

// Suggests a node name from the provider and region already picked by
// this point in the wizard, e.g. "hetzner-fsn1". Always starts with the
// provider id (a fixed lowercase word), so the result always satisfies
// the name field's own ^[a-z][a-z0-9-]*$ pattern below.
function nodeNameFrom(provider: ProviderId, region: string): string {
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
  return (
    <Dialog open={open} onOpenChange={setOpen}>
      {controlled ? null : (
        <DialogTrigger render={<Button size="sm" />}>
          <PlusGlassIcon size="1.4em" />
          {triggerLabel ?? t('list.addServer')}
        </DialogTrigger>
      )}
      <DialogContent className="sm:max-w-[min(92vw,56rem)]">
        <WizardBody
          key={open ? 'open' : 'closed'}
          preselect={preselect}
          highlight={highlight}
          builds={builds}
          sshHost={sshHost}
          sshName={sshName}
          onBuildMachine={onBuildMachine}
          onClose={() => setOpen(false)}
        />
      </DialogContent>
    </Dialog>
  )
}

function WizardBody({
  onClose,
  preselect,
  highlight,
  builds,
  sshHost,
  sshName,
  onBuildMachine,
}: {
  onClose: () => void
  preselect?: ProviderId | 'custom' | 'ssh'
  highlight: boolean
  builds: boolean
  sshHost?: string
  sshName?: string
  onBuildMachine?: () => void
}) {
  const { t } = useTranslation('nodes')
  const navigate = useNavigate()
  const [step, setStep] = useState<Step>(
    sshHost || preselect === 'ssh'
      ? 'ssh'
      : preselect === 'custom'
        ? 'manual'
        : preselect && !highlight
          ? 'region'
          : 'method',
  )
  const [picked, setPicked] = useState<MethodChoice | null>(null)
  const [provider, setProvider] = useState<ProviderId | null>(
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
  const [controlPlaneAddr, setControlPlaneAddr] = useState(
    () => `${window.location.hostname}:9443`,
  )
  const [provisionId, setProvisionId] = useState<string | null>(null)
  const bodyRef = useRef<HTMLDivElement>(null)
  const prevStep = useRef(step)
  // Move focus to the new step title so keyboard and screen reader users land on it.
  useEffect(() => {
    if (prevStep.current === step) return
    prevStep.current = step
    const title = bodyRef.current?.querySelector<HTMLElement>(
      '[data-slot="dialog-title"]',
    )
    title?.setAttribute('tabindex', '-1')
    title?.focus()
  }, [step])

  const providers = useNodeProviders()
  const regions = useNodeProviderRegions(provider ?? '', step === 'region')
  const sizes = useNodeProviderSizes(provider ?? '', region, step === 'size')
  const createProvision = useCreateNodeProvision()
  // Only Oracle has Flex ids; every other provider lists as fixed sizes.
  const oracleSplit =
    provider === 'oracle'
      ? splitOracleSizes(sizes.data ?? [])
      : { fixed: sizes.data ?? [], flex: [] }
  const provision = useNodeProvision(step === 'progress' ? provisionId : null)

  const connectedSet = new Set(
    (providers.data ?? []).filter(isProviderConnected).map((x) => x.provider),
  )
  // A highlighted provider only counts once it is known to be connected, else SSH stays chosen.
  const highlighted: MethodChoice =
    highlight &&
    preselect &&
    preselect !== 'custom' &&
    connectedSet.has(preselect)
      ? preselect
      : 'ssh'
  const choice: MethodChoice = picked ?? highlighted
  const canContinue =
    choice === 'ssh' || choice === 'command' || connectedSet.has(choice)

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
            : nodeProviderBrand(provider ?? choice)

  return (
    <WizardShell
      phase={phase}
      brand={chosenBrand}
      omit={step === 'ssh' || step === 'manual' ? ['prepare', 'review'] : []}
    >
      <div ref={bodyRef} className="space-y-4">
        {renderStep()}
      </div>
    </WizardShell>
  )

  function renderStep() {
    if (step === 'manual') {
      return (
        <ManualEnrollFields onDone={onClose} onBack={() => setStep('method')} />
      )
    }

    if (step === 'ssh') {
      return (
        <SSHEnrollFields
          initialHost={sshHost}
          initialName={sshName}
          onDone={onClose}
          onBack={() => setStep('method')}
        />
      )
    }

    if (step === 'method') {
      return (
        <>
          <DialogHeader>
            <DialogTitle>{t('wizard.step1Title')}</DialogTitle>
            <DialogDescription>
              {t('wizard.step1Description')}
            </DialogDescription>
          </DialogHeader>
          <AddNodeMethodList
            connected={connectedSet}
            loading={providers.isLoading}
            choice={choice}
            onChoose={setPicked}
            onBuildMachine={
              onBuildMachine
                ? () => {
                    onClose()
                    onBuildMachine()
                  }
                : undefined
            }
            onKubernetes={() => {
              onClose()
              void navigate({ to: '/clusters' })
            }}
          />
          <DialogFooter>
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
          </DialogFooter>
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
              <SelectTrigger className="w-full">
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
                <OracleFlexSizes
                  shapes={oracleSplit.flex}
                  value={size}
                  onChange={setSize}
                />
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
              },
              {
                onSuccess: (created) => {
                  setProvisionId(created.id)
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
          continueDisabled={createProvision.isPending}
        >
          <dl className="grid grid-cols-2 gap-y-2 text-sm">
            <dt className="text-muted-foreground">
              {t('wizard.cloud.summaryProvider')}
            </dt>
            <dd>{provider ? labelOf(PROVIDER_LABELS, provider) : '-'}</dd>
            <dt className="text-muted-foreground">
              {t('wizard.cloud.summaryRegion')}
            </dt>
            <dd>{region}</dd>
            <dt className="text-muted-foreground">
              {t('wizard.cloud.summarySize')}
            </dt>
            <dd>{size}</dd>
            <dt className="text-muted-foreground">
              {t('wizard.cloud.summaryName')}
            </dt>
            <dd className="break-all font-mono">{name}</dd>
            <dt className="text-muted-foreground">
              {t('wizard.cloud.summaryRole')}
            </dt>
            <dd className="capitalize">{role}</dd>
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
          {createProvision.isError &&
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
                createProvision.error.status === 409 ? (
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
        </StepShell>
      )
    }

    // step === 'progress'
    const status = provision.data?.status
    return (
      <>
        <DialogHeader>
          <DialogTitle>{t('wizard.cloud.creatingNode')}</DialogTitle>
          <DialogDescription>
            {t('wizard.cloud.creatingNodeBody')}
          </DialogDescription>
        </DialogHeader>
        <ProvisionProgress
          status={status}
          failureReason={provision.data?.failure_reason}
        />
        <DialogFooter>
          {status === 'ready' ? (
            <Button
              type="button"
              onClick={() => {
                onClose()
                if (provision.data?.node_id) {
                  void navigate({
                    to: '/nodes/$id',
                    params: { id: provision.data.node_id },
                  })
                }
              }}
            >
              {t('wizard.cloud.viewNode')}
            </Button>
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
                {t('actions.retry', { ns: 'common' })}
              </Button>
            </>
          ) : (
            <Button type="button" variant="outline" onClick={onClose}>
              {t('wizard.cloud.closeKeepsProvisioning')}
            </Button>
          )}
        </DialogFooter>
      </>
    )
  }
}
