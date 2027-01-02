import { formatTime } from '@/lib/formatDate'
import { BriefText } from '@/components/ui/brief-text'
import { useEffect, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  ArrowLeftGlassIcon,
  PlusGlassIcon,
  ServerGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import {
  DialogDescription,
  DialogTitle,
  DialogTrigger,
} from '@/components/ui/dialog'
import {
  ModalFooter,
  ModalHeader,
  ModalShell,
} from '@/components/ui/modal-shell'

import { StepHeader } from './addNode/WizardShell'
import { serviceInstallCommand } from './addNode/serviceCommand'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { AddNodeDone } from './addNode/AddNodeDone'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { Field, FieldDescription, FieldLabel } from '@/components/ui/field'
import { useCreateNodeJoinToken } from '../queries/nodes'
import { useMeshSettings } from '../queries/meshSettings'
import { updatesQueryOptions } from '../queries/updates'
import { useBrand } from '../hooks/useBrand'
import { looksLikeMac } from '../lib/installAgent'
import { BrandIcon } from './BrandIcon'
import type { NodeJoinTokenResponse } from '../types/nodeDetail'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { RecommendFirstShell } from './schedule/RecommendFirstShell'
import { CommandBlock } from './nodes/CommandBlock'
import { LazyNodeOnboardingPanel } from './nodes/LazyNodeOnboarding'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'

type JoinRuntime =
  'docker' | 'podman' | 'binary' | 'service' | 'cloudinit' | 'macos'

const NODE_NAME_PATTERN = /^[a-z][a-z0-9-]*$/
const LABEL_PATTERN = /^[A-Za-z0-9]([A-Za-z0-9._-]{0,61}[A-Za-z0-9])?$/
const AUTO_PROVIDER = 'auto'
const PROVIDERS = [
  'aws',
  'gcp',
  'azure',
  'hetzner',
  'digitalocean',
  'home',
  'other',
] as const

function labelInvalid(v: string): boolean {
  return v !== '' && !LABEL_PATTERN.test(v)
}

// Add-node dialog for the "I already have a server" path. The cloud
// wizard (AddNodeWizard.tsx) reuses ManualEnrollFields as its own step.
export function AddNodeDialog() {
  const { t } = useTranslation('nodes')
  const [open, setOpen] = useState(false)
  const [tokenShown, setTokenShown] = useState(false)
  return (
    <ModalShell
      open={open}
      onOpenChange={setOpen}
      size="md"
      keepOpenOnOutsidePress={tokenShown}
      trigger={
        <DialogTrigger render={<Button size="sm" />}>
          <PlusGlassIcon size="1.4em" />
          {t('join.trigger')}
        </DialogTrigger>
      }
      focusBody
    >
      <ManualEnrollFields
        key={open ? 'open' : 'closed'}
        onDone={() => setOpen(false)}
        onTokenShown={setTokenShown}
      />
    </ModalShell>
  )
}

// Two phases: a small form (address, optional name, mesh), then the
// single-use token with the server-built join commands.
export function ManualEnrollFields({
  onDone,
  onBack,
  inShell = false,
  onTokenShown,
}: {
  onDone: () => void
  onBack?: () => void
  /** Inside a ModalShell the shell owns the title and footer. */
  inShell?: boolean
  /** Tells the shell a one-time token is on screen. */
  onTokenShown?: (shown: boolean) => void
}) {
  const { t } = useTranslation('nodes')
  const brand = useBrand()
  const [created, setCreated] = useState<NodeJoinTokenResponse | null>(null)
  const [nodeName, setNodeName] = useState('')
  const [mesh, setMesh] = useState(false)
  const [meshTouched, setMeshTouched] = useState(false)
  const [addrTouched, setAddrTouched] = useState(false)
  const [runtime, setRuntime] = useState<JoinRuntime | null>(null)
  const [provider, setProvider] = useState<string>(AUTO_PROVIDER)
  const [advancedOpen, setAdvancedOpen] = useState(false)
  const [region, setRegion] = useState('')
  const [zone, setZone] = useState('')
  // Until the server reports the advertise address (the only name the agent
  // certificate covers), fall back to the dashboard hostname on the agent port.
  const [controlPlaneAddr, setControlPlaneAddr] = useState(
    () => `${window.location.hostname}:9443`,
  )
  const createJoinToken = useCreateNodeJoinToken()
  const tokenShown = created !== null
  useEffect(() => {
    onTokenShown?.(tokenShown)
    return () => onTokenShown?.(false)
  }, [tokenShown, onTokenShown])
  // Without this an expired command looks usable and the wait never ends.
  const [expiredToken, setExpiredToken] = useState<string | null>(null)
  useEffect(() => {
    if (!created) return
    const left = Date.parse(created.expires_at) - Date.now()
    if (Number.isNaN(left)) return
    const timer = setTimeout(
      () => setExpiredToken(created.token),
      Math.max(left, 0),
    )
    return () => clearTimeout(timer)
  }, [created])
  const meshSettings = useMeshSettings()
  // Read only once a command is shown, to pin the agent to this release.
  const updates = useQuery({ ...updatesQueryOptions(), enabled: tokenShown })
  const advertisedAddr = meshSettings.data?.agent_addr
  const meshConfigured = meshSettings.data?.configured

  // Derived, not synced: the user's edit wins, else the server's value.
  const effectiveAddr = addrTouched
    ? controlPlaneAddr
    : (advertisedAddr ?? controlPlaneAddr)
  const effectiveMesh = meshTouched ? mesh : (meshConfigured ?? false)

  const trimmedName = nodeName.trim()
  const nameInvalid = trimmedName !== '' && !NODE_NAME_PATTERN.test(trimmedName)
  const regionInvalid = labelInvalid(region.trim())
  const zoneInvalid = labelInvalid(zone.trim())

  function generate() {
    const addr = effectiveAddr.trim()
    createJoinToken.mutate(
      {
        control_plane_addr: addr || undefined,
        node_name: trimmedName || undefined,
        mesh: effectiveMesh || undefined,
        provider: provider === AUTO_PROVIDER ? undefined : provider,
        region: region.trim() || undefined,
        zone: zone.trim() || undefined,
      },
      { onSuccess: setCreated },
    )
  }

  if (created) {
    const commands = created.join_commands
    const macos = commands?.macos
    // The Mac join does not set up the mesh, so only offer it first without it.
    const activeRuntime: JoinRuntime =
      runtime ??
      (macos && !effectiveMesh && looksLikeMac(navigator.userAgent)
        ? 'macos'
        : 'docker')
    const fallbackCommand = [
      `APP_CONTROL_PLANE_ADDR=${effectiveAddr.trim()}`,
      `APP_JOIN_TOKEN=${created.token}`,
      created.ca_fingerprint
        ? `APP_CA_FINGERPRINT=${created.ca_fingerprint}`
        : null,
      `./${brand.BinaryName}-agent`,
    ]
      .filter(Boolean)
      .join(' ')
    const serviceCommand = serviceInstallCommand({
      token: created.token,
      addr: (created.control_plane_addr ?? effectiveAddr).trim(),
      fingerprint: created.ca_fingerprint,
      name: trimmedName,
      mesh: effectiveMesh,
      version: updates.data?.current_version,
    })
    const expires = formatTime(created.expires_at, {
      hour: '2-digit',
      minute: '2-digit',
    })

    return (
      <>
        {inShell ? (
          <StepHeader
            title={t('join.createdTitle')}
            description={t('join.createdDescription')}
          />
        ) : (
          <ModalHeader>
            <DialogTitle>{t('join.createdTitle')}</DialogTitle>
            <DialogDescription>
              {t('join.createdDescription')}
            </DialogDescription>
          </ModalHeader>
        )}

        {expiredToken === created.token ? (
          <Alert variant="destructive" className="flex items-center gap-2">
            <TriangleAlertGlassIcon className="size-6 shrink-0 text-tone-warning" />
            <p className="flex-1 text-sm">{t('builders.add.expired')}</p>
            <Button
              type="button"
              size="sm"
              variant="outline"
              onClick={() => setCreated(null)}
            >
              {t('join.back')}
            </Button>
          </Alert>
        ) : (
          <Alert variant="warning" className="flex items-start gap-2">
            <TriangleAlertGlassIcon className="mt-0.5 size-6 shrink-0 text-tone-warning" />
            <p className="text-sm">{t('join.singleUse', { time: expires })}</p>
          </Alert>
        )}

        {commands ? (
          <Tabs
            value={activeRuntime}
            onValueChange={(v) => setRuntime(v as JoinRuntime)}
          >
            <TabsList>
              <TabsTrigger value="docker">
                {t('join.runtime.docker')}
              </TabsTrigger>
              <TabsTrigger value="podman">
                {t('join.runtime.podman')}
              </TabsTrigger>
              <TabsTrigger value="binary">
                {t('join.runtime.binary')}
              </TabsTrigger>
              {serviceCommand ? (
                <TabsTrigger value="service">
                  {t('join.runtime.service')}
                </TabsTrigger>
              ) : null}
              {commands.cloud_init ? (
                <TabsTrigger value="cloudinit">
                  {t('join.runtime.cloudInit')}
                </TabsTrigger>
              ) : null}
              {macos ? (
                <TabsTrigger value="macos">
                  <BrandIcon name="apple" mono className="size-4" />
                  {t('installAgent.macos')}
                </TabsTrigger>
              ) : null}
            </TabsList>
            <TabsContent value="docker">
              <CommandBlock
                id="node-join-docker"
                label={t('join.dockerLabel')}
                hint={t('join.dockerHint')}
                value={commands.docker}
              />
            </TabsContent>
            <TabsContent value="podman">
              <CommandBlock
                id="node-join-podman"
                label={t('join.podmanLabel')}
                hint={t('join.podmanHint')}
                value={commands.podman ?? commands.docker}
              />
              <CommandBlock
                id="node-join-podman-socket"
                label={t('join.podmanSocketLabel')}
                value="sudo systemctl enable --now podman.socket"
              />
            </TabsContent>
            <TabsContent value="binary">
              <CommandBlock
                id="node-join-binary"
                label={t('join.binaryLabel')}
                hint={t('join.binaryHint')}
                value={commands.binary}
              />
            </TabsContent>
            {serviceCommand ? (
              <TabsContent value="service">
                <CommandBlock
                  id="node-join-service"
                  label={t('join.serviceLabel')}
                  hint={t('join.serviceHint')}
                  value={serviceCommand}
                />
              </TabsContent>
            ) : null}
            {commands.cloud_init ? (
              <TabsContent value="cloudinit">
                <CommandBlock
                  id="node-join-cloud-init"
                  label={t('join.cloudInitLabel')}
                  hint={t('join.cloudInitHint')}
                  value={commands.cloud_init}
                />
              </TabsContent>
            ) : null}
            {macos ? (
              <TabsContent value="macos" className="space-y-2">
                <CommandBlock
                  id="node-join-macos"
                  label={t('installAgent.macosLabel')}
                  hint={t('installAgent.macosHint', { time: expires })}
                  value={macos}
                />
                <p className="text-xs text-muted-foreground">
                  {t('installAgent.macosNote')}
                </p>
              </TabsContent>
            ) : null}
          </Tabs>
        ) : (
          <CommandBlock
            id="node-join-fallback"
            label={t('join.fallbackLabel')}
            hint={t('join.fallbackHint')}
            value={fallbackCommand}
          />
        )}

        <CommandBlock
          id="node-join-token"
          label={t('join.tokenLabel')}
          value={created.token}
          hint={trimmedName ? t('join.afterRunLive') : t('join.afterRun')}
        />

        {trimmedName ? (
          <LazyNodeOnboardingPanel nodeName={trimmedName} />
        ) : null}

        <ModalFooter>
          <AddNodeDone nodeName={trimmedName || undefined} onClose={onDone} />
        </ModalFooter>
      </>
    )
  }

  const heading = (
    <>
      {onBack ? (
        <Button
          type="button"
          variant="ghost"
          size="icon-sm"
          onClick={onBack}
          aria-label={t('join.back')}
        >
          <ArrowLeftGlassIcon size="1.4em" />
        </Button>
      ) : null}
      <ServerGlassIcon className="size-5 text-muted-foreground" />
      {t('join.title')}
    </>
  )

  return (
    <>
      {inShell ? (
        <StepHeader title={heading} description={t('join.description')} />
      ) : (
        <ModalHeader>
          <DialogTitle className="flex items-center gap-2">
            {heading}
          </DialogTitle>
          <DialogDescription>{t('join.description')}</DialogDescription>
        </ModalHeader>
      )}

      <div className="grid gap-3 sm:grid-cols-2">
        <Field>
          <FieldLabel htmlFor="node-control-plane-addr">
            {t('join.addrLabel')}
          </FieldLabel>
          <Input
            id="node-control-plane-addr"
            value={effectiveAddr}
            onChange={(e) => {
              setAddrTouched(true)
              setControlPlaneAddr(e.target.value)
            }}
            className="font-mono text-xs"
          />
          <BriefText text={t('join.addrHint')} className="text-xs" />
        </Field>

        <Field>
          <FieldLabel htmlFor="node-join-name">
            {t('join.nameLabel')}
          </FieldLabel>
          <Input
            id="node-join-name"
            value={nodeName}
            placeholder={t('join.namePlaceholder')}
            aria-invalid={nameInvalid}
            onChange={(e) => setNodeName(e.target.value)}
            className="font-mono text-xs"
          />
          <FieldDescription>
            {nameInvalid ? t('join.nameInvalid') : t('join.nameHint')}
          </FieldDescription>
        </Field>
      </div>

      {createJoinToken.isError ? (
        <Alert variant="destructive">
          <TriangleAlertGlassIcon className="text-tone-warning" size="1.7em" />
          <AlertDescription>{createJoinToken.error.message}</AlertDescription>
        </Alert>
      ) : null}

      <RecommendFirstShell
        bare
        label={t('join.title')}
        recommended={null}
        advancedOpen={advancedOpen}
        onAdvancedChange={setAdvancedOpen}
        advancedLabel={t('join.advanced')}
        onSubmit={generate}
        advanced={
          <div className="space-y-3">
            <Field>
              <FieldLabel htmlFor="node-join-provider">
                {t('join.providerLabel')}
              </FieldLabel>
              <Select
                value={provider}
                onValueChange={(v) => setProvider(v ?? AUTO_PROVIDER)}
              >
                <SelectTrigger id="node-join-provider" className="w-full">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value={AUTO_PROVIDER}>
                    {t('join.providerAuto')}
                  </SelectItem>
                  {PROVIDERS.map((p) => (
                    <SelectItem key={p} value={p}>
                      {t(`join.providers.${p}`)}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
              <FieldDescription>{t('join.providerHint')}</FieldDescription>
            </Field>

            {provider !== AUTO_PROVIDER ? (
              <div className="grid gap-3 sm:grid-cols-2">
                <Field>
                  <FieldLabel htmlFor="node-join-region">
                    {t('join.regionLabel')}
                  </FieldLabel>
                  <Input
                    id="node-join-region"
                    value={region}
                    aria-invalid={regionInvalid}
                    onChange={(e) => setRegion(e.target.value)}
                    className="font-mono text-xs"
                  />
                  {regionInvalid ? (
                    <FieldDescription>
                      {t('join.domainInvalid')}
                    </FieldDescription>
                  ) : null}
                </Field>
                <Field>
                  <FieldLabel htmlFor="node-join-zone">
                    {t('join.zoneLabel')}
                  </FieldLabel>
                  <Input
                    id="node-join-zone"
                    value={zone}
                    aria-invalid={zoneInvalid}
                    onChange={(e) => setZone(e.target.value)}
                    className="font-mono text-xs"
                  />
                  {zoneInvalid ? (
                    <FieldDescription>
                      {t('join.domainInvalid')}
                    </FieldDescription>
                  ) : null}
                </Field>
              </div>
            ) : null}

            <div className="space-y-1">
              <label className="flex items-center gap-2 text-sm">
                <Checkbox
                  checked={effectiveMesh}
                  onCheckedChange={(checked) => {
                    setMeshTouched(true)
                    setMesh(checked === true)
                  }}
                />
                {t('join.meshLabel')}
              </label>
              <BriefText text={t('join.meshHint')} className="text-xs" />
            </div>
          </div>
        }
        footer={
          <Button
            type="button"
            disabled={
              createJoinToken.isPending ||
              nameInvalid ||
              regionInvalid ||
              zoneInvalid
            }
            onClick={generate}
          >
            {createJoinToken.isPending
              ? t('join.generating')
              : t('join.generate')}
          </Button>
        }
      />
    </>
  )
}
