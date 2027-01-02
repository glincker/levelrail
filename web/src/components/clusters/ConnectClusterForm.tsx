import { useState, type FormEvent, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { PlusGlassIcon } from '@thesvg/ui-react'
import { WizardShell } from '@/components/addNode/WizardShell'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Field, FieldError } from '@/components/ui/field'
import { SecretInput } from '@/components/ui/secret-input'
import { SegmentedControl } from '@/components/ui/segmented-control'
import { Textarea } from '@/components/ui/textarea'
import { toast } from '@/components/ui/toast'
import { AgentConnectForm } from './AgentConnectForm'
import { AksConnectForm } from './AksConnectForm'
import { ConnectGuide, type ConnectMode } from './ConnectGuide'
import { ConnectedNextStep } from './ConnectedNextStep'
import { ConnectPathGuide } from './ConnectPathGuide'
import { EksConnectForm } from './EksConnectForm'
import { GkeConnectForm } from './GkeConnectForm'
import { suggestClusterName } from '../../lib/clusterName'
import {
  isLocalClustersDisabled,
  useConnectCluster,
} from '../../queries/clusters'
import type { ConnectClusterInput } from '../../types/clusters'

type Mode = ConnectMode

const NAME_RE = /^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$/

const MODE_BRAND: Record<Mode, string> = {
  token: 'kubernetes',
  kubeconfig: 'kubernetes',
  eks: 'amazon-eks',
  gke: 'google-cloud',
  aks: 'azure-aks',
  agent: 'kubernetes',
}

export function ConnectClusterForm({
  existing,
  startWithGuide = false,
  initialMode = 'token',
}: Readonly<{
  existing: readonly string[]
  startWithGuide?: boolean
  initialMode?: Mode
}>) {
  const { t } = useTranslation('clusters')
  const connect = useConnectCluster()
  const [mode, setMode] = useState<Mode>(initialMode)
  const [name, setName] = useState('')
  const [nameTouched, setNameTouched] = useState(false)
  const [server, setServer] = useState('')
  const [token, setToken] = useState('')
  const [ca, setCa] = useState('')
  const [kubeconfig, setKubeconfig] = useState('')
  const [context, setContext] = useState('')
  const [allowAdmin, setAllowAdmin] = useState(false)
  const [isLocal, setIsLocal] = useState(false)
  const [showGuide, setShowGuide] = useState(startWithGuide)
  const [connected, setConnected] = useState<string | null>(null)

  const effectiveName = nameTouched ? name : suggestClusterName(server)
  const taken = existing.includes(effectiveName)
  const nameValid = NAME_RE.test(effectiveName) && !taken
  const credsReady =
    mode === 'token'
      ? server.trim() !== '' && token.trim() !== ''
      : mode === 'kubeconfig' && kubeconfig.trim() !== ''
  const canSubmit = nameValid && credsReady && !connect.isPending

  // Secrets are cleared on success so a pasted kubeconfig is never shown again.
  function reset() {
    setName('')
    setNameTouched(false)
    setServer('')
    setToken('')
    setCa('')
    setKubeconfig('')
    setContext('')
    setAllowAdmin(false)
    setIsLocal(false)
  }

  function submit(e: FormEvent) {
    e.preventDefault()
    if (!canSubmit) return
    const base: ConnectClusterInput =
      mode === 'token'
        ? {
            name: effectiveName,
            server: server.trim(),
            token: token.trim(),
            ...(ca.trim() ? { ca: ca.trim() } : {}),
          }
        : {
            name: effectiveName,
            kubeconfig,
            ...(context.trim() ? { context: context.trim() } : {}),
          }
    const input: ConnectClusterInput = {
      ...base,
      ...(allowAdmin ? { allow_cluster_admin: true } : {}),
      ...(isLocal ? { kind: 'local' as const } : {}),
    }
    connect.mutate(input, {
      onSuccess: () => {
        toast.add({ title: t('connect.done'), type: 'success' })
        setConnected(effectiveName)
        reset()
      },
    })
  }

  const errorText = connect.error?.message ?? ''
  const localOff = isLocalClustersDisabled(connect.error)
  const adminRefused = /cluster-admin/i.test(errorText)
  const blocked = !adminRefused && /refused|unusable/i.test(errorText)

  const phases = {
    choose: t('wizard.phase.choose'),
    prepare: t('wizard.phase.prepare'),
    review: t('wizard.phase.review'),
    connect: t('wizard.phase.connect'),
  }
  const shell = (body: ReactNode) => (
    <WizardShell
      phase={
        showGuide
          ? 'choose'
          : connected
            ? 'connect'
            : connect.isPending
              ? 'review'
              : 'prepare'
      }
      brand={showGuide ? null : MODE_BRAND[mode]}
      title={t('wizard.title')}
      phases={phases}
    >
      {body}
    </WizardShell>
  )

  if (showGuide) {
    return shell(
      <ConnectGuide
        onPick={(picked) => {
          setMode(picked)
          setConnected(null)
          setShowGuide(false)
        }}
      />,
    )
  }

  const modeSwitch = (
    <div className="flex flex-wrap items-center gap-2">
      <Button
        type="button"
        variant="ghost"
        size="sm"
        onClick={() => {
          setShowGuide(true)
        }}
      >
        {t('chooser.open')}
      </Button>
      <SegmentedControl<Mode>
        aria-label={t('connect.mode')}
        value={mode}
        onValueChange={setMode}
        options={[
          { value: 'token', label: t('connect.modeToken') },
          { value: 'kubeconfig', label: t('connect.modeKubeconfig') },
          { value: 'eks', label: t('connect.modeEks') },
          { value: 'gke', label: t('connect.modeGke') },
          { value: 'aks', label: t('connect.modeAks') },
          { value: 'agent', label: t('connect.modeAgent') },
        ]}
      />
    </div>
  )

  const next = connected ? (
    <ConnectedNextStep
      name={connected}
      onDismiss={() => {
        setConnected(null)
      }}
    />
  ) : null

  const frame = (form: ReactNode) =>
    shell(
      <div className="flex flex-col gap-3">
        {next}
        <ConnectPathGuide mode={mode} />
        {form}
      </div>,
    )

  if (mode === 'eks') {
    return frame(
      <EksConnectForm
        existing={existing}
        modeSwitch={modeSwitch}
        onConnected={setConnected}
      />,
    )
  }

  if (mode === 'gke') {
    return frame(
      <GkeConnectForm
        existing={existing}
        modeSwitch={modeSwitch}
        onConnected={setConnected}
      />,
    )
  }

  if (mode === 'agent') {
    return frame(
      <AgentConnectForm existing={existing} modeSwitch={modeSwitch} />,
    )
  }

  if (mode === 'aks') {
    return frame(
      <AksConnectForm
        existing={existing}
        modeSwitch={modeSwitch}
        onConnected={setConnected}
      />,
    )
  }

  return frame(
    <form
      onSubmit={submit}
      aria-label={t('connect.title')}
      className="flex flex-col gap-3 rounded-(--glinr-radius-card) bg-card p-3 shadow-(--glinr-elev-1)"
    >
      <div className="flex flex-wrap items-end gap-3">
        <h2 className="mr-auto text-sm font-semibold">{t('connect.title')}</h2>
        {modeSwitch}
      </div>

      <div className="grid gap-3 md:grid-cols-[minmax(0,12rem)_1fr_1fr]">
        <Field className="gap-1">
          <Label htmlFor="cluster-name">{t('connect.name')}</Label>
          <Input
            id="cluster-name"
            value={effectiveName}
            autoComplete="off"
            aria-invalid={effectiveName !== '' && !nameValid}
            onChange={(e) => {
              setName(e.target.value)
              setNameTouched(true)
            }}
          />
          {taken ? (
            <FieldError className="text-xs">
              {t('connect.nameTaken')}
            </FieldError>
          ) : null}
        </Field>
        {mode === 'token' ? (
          <>
            <div className="flex flex-col gap-1">
              <Label htmlFor="cluster-server">{t('connect.server')}</Label>
              <Input
                id="cluster-server"
                value={server}
                placeholder={t('connect.serverPlaceholder')}
                autoComplete="off"
                inputMode="url"
                onChange={(e) => {
                  setServer(e.target.value)
                }}
              />
            </div>
            <div className="flex flex-col gap-1">
              <Label htmlFor="cluster-token">{t('connect.token')}</Label>
              <SecretInput
                id="cluster-token"
                value={token}
                onChange={(e) => {
                  setToken(e.target.value)
                }}
              />
            </div>
          </>
        ) : (
          <div className="flex flex-col gap-1 md:col-span-2">
            <Label htmlFor="cluster-context">{t('connect.context')}</Label>
            <Input
              id="cluster-context"
              value={context}
              placeholder={t('connect.contextPlaceholder')}
              autoComplete="off"
              onChange={(e) => {
                setContext(e.target.value)
              }}
            />
          </div>
        )}
      </div>

      {mode === 'token' ? (
        <div className="flex flex-col gap-1">
          <Label htmlFor="cluster-ca">{t('connect.ca')}</Label>
          <Textarea
            id="cluster-ca"
            value={ca}
            rows={2}
            spellCheck={false}
            autoComplete="off"
            className="min-h-10 font-mono text-xs"
            placeholder={t('connect.caPlaceholder')}
            onChange={(e) => {
              setCa(e.target.value)
            }}
          />
          <p className="text-xs text-muted-foreground">{t('connect.caHint')}</p>
        </div>
      ) : (
        <div className="flex flex-col gap-1">
          <Label htmlFor="cluster-kubeconfig">{t('connect.kubeconfig')}</Label>
          <Textarea
            id="cluster-kubeconfig"
            value={kubeconfig}
            rows={4}
            spellCheck={false}
            autoComplete="off"
            className="font-mono text-xs"
            placeholder={t('connect.kubeconfigPlaceholder')}
            onChange={(e) => {
              setKubeconfig(e.target.value)
            }}
          />
          <p className="text-xs text-muted-foreground">
            {t('connect.kubeconfigHint')}
          </p>
        </div>
      )}

      {connect.isError ? (
        <div role="alert" className="text-sm text-destructive">
          <p>{localOff ? t('connect.localDisabled') : errorText}</p>
          {localOff ? (
            <p className="text-xs text-muted-foreground">
              {t('connect.localDisabledHint')}{' '}
              <a
                href="/settings/security-runtime"
                className="underline underline-offset-2"
              >
                {t('connect.localDisabledLink')}
              </a>
            </p>
          ) : null}
          {blocked ? (
            <p className="text-xs text-muted-foreground">
              {t('privateApiBlocked')}
            </p>
          ) : null}
        </div>
      ) : null}

      <div className="flex flex-col gap-1">
        <label
          htmlFor="cluster-allow-admin"
          className="flex items-center gap-2 text-sm"
        >
          <Checkbox
            id="cluster-allow-admin"
            checked={allowAdmin}
            onCheckedChange={(checked) => {
              setAllowAdmin(checked === true)
            }}
          />
          {t('connect.allowClusterAdmin')}
        </label>
        {allowAdmin ? (
          <p role="note" className="text-xs text-destructive">
            {t('connect.allowClusterAdminWarning')}
          </p>
        ) : null}
      </div>

      <div className="flex flex-col gap-1">
        <label
          htmlFor="cluster-local"
          className="flex items-center gap-2 text-sm"
        >
          <Checkbox
            id="cluster-local"
            checked={isLocal}
            onCheckedChange={(checked) => {
              setIsLocal(checked === true)
            }}
          />
          {t('connect.local')}
        </label>
        <p className="text-xs text-muted-foreground">
          {t('connect.localHint')}
        </p>
      </div>

      <div className="flex justify-end">
        <Button type="submit" size="sm" disabled={!canSubmit}>
          <PlusGlassIcon size="1.2em" aria-hidden="true" />
          {connect.isPending ? t('connect.pending') : t('connect.submit')}
        </Button>
      </div>
    </form>,
  )
}
