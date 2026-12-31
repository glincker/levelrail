import { WizardStepFooter } from './kit/WizardStepFooter'
import { optionCardClass } from '@/components/ui/option-card'
import { LiftCheck } from '@/components/ui/lift-check'
import { useContext, useState } from 'react'
import { AddNodeDone } from './addNode/AddNodeDone'
import { MapReturnContext } from './addNode/mapReturn'
import { StepHeader, useFocusStepTitle } from './addNode/WizardShell'
import { useTranslation } from 'react-i18next'
import {
  KeyGlassIcon,
  ShieldCheckGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import { ModalFooter } from '@/components/ui/modal-shell'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Textarea } from '@/components/ui/textarea'
import {
  Field,
  FieldDescription,
  FieldError,
  FieldLabel,
} from '@/components/ui/field'
import { hostProblem, sshUserProblem } from '../lib/formChecks'
import {
  parseSshTarget,
  sshTargetProblem,
  type SshTarget,
} from '../lib/sshTarget'
import { PasteToFill, type PasteFilled } from './forms/PasteToFill'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { SSHProvisionProgress } from './AddNodeWizardSteps'
import { SSHHostKeyVerify } from './AddNodeWizardSSHVerify'
import {
  useCreateSSHNodeProvision,
  usePreflightSSHNodeProvision,
  useSSHNodeProvision,
} from '../queries/nodeSSHProvision'
import type { SSHHostKey } from '../types/nodeSSHProvision'

type AuthMethod = 'key' | 'password'
// target -> verify (host key, read without credentials) -> form -> progress.
type Phase = 'target' | 'verify' | 'form' | 'progress'

// SSHEnrollFields is the wizard's third path: adopt a machine the
// operator already has by installing the agent over SSH. No credential is
// sent until the operator has confirmed the server's host key.
export function SSHEnrollFields({
  onDone,
  onBack,
  initialHost = '',
  initialName = '',
}: {
  onDone: () => void
  onBack: () => void
  initialHost?: string
  initialName?: string
}) {
  const { t } = useTranslation(['nodes', 'formChecks'])
  const [phase, setPhase] = useState<Phase>('target')
  useFocusStepTitle(phase)
  const [host, setHost] = useState(initialHost)
  const [port, setPort] = useState('22')
  const [hostKeys, setHostKeys] = useState<SSHHostKey[]>([])
  const [fingerprint, setFingerprint] = useState('')
  const [confirmed, setConfirmed] = useState(false)
  const [username, setUsername] = useState('root')
  const [authMethod, setAuthMethod] = useState<AuthMethod>('key')
  const [privateKey, setPrivateKey] = useState('')
  const [passphrase, setPassphrase] = useState('')
  const [password, setPassword] = useState('')
  const [name, setName] = useState(initialName)
  const [role, setRole] = useState<'general' | 'build'>('general')
  const [controlPlaneAddr, setControlPlaneAddr] = useState(
    () => `${window.location.hostname}:9443`,
  )
  const [provisionId, setProvisionId] = useState<string | null>(null)

  const map = useContext(MapReturnContext)

  const preflight = usePreflightSSHNodeProvision()
  const createProvision = useCreateSSHNodeProvision()
  const provision = useSSHNodeProvision(
    phase === 'progress' ? provisionId : null,
  )
  const portNumber = port ? Number(port) : 22
  const hostIssue = hostProblem(host)
  const portValid = portNumber >= 1 && portNumber <= 65535
  const userIssue = sshUserProblem(username)

  const fillFromSsh = (target: SshTarget): PasteFilled => {
    const before = { host, port, username }
    setHost(target.host)
    setPort(target.port)
    if (target.username) setUsername(target.username)
    const filled = [
      t('wizard.ssh.host'),
      t('wizard.ssh.port'),
      target.username && t('wizard.ssh.username'),
    ].filter((f): f is string => Boolean(f))
    return {
      what: t('paste.ssh.what'),
      fields: filled,
      note: target.keyIgnored ? t('paste.ssh.key') : undefined,
      undo: () => {
        setHost(before.host)
        setPort(before.port)
        setUsername(before.username)
      },
    }
  }

  const backToTarget = () => {
    setConfirmed(false)
    setFingerprint('')
    setHostKeys([])
    setPhase('target')
  }

  if (phase === 'progress') {
    const status = provision.data?.status
    return (
      <>
        <StepHeader
          title={t('wizard.ssh.title')}
          description={t('wizard.ssh.progressBody')}
        />
        <SSHProvisionProgress
          status={status}
          detectedOS={provision.data?.detected_os}
          detectedArch={provision.data?.detected_arch}
          log={provision.data?.log}
          failureReason={provision.data?.failure_reason}
          target={{ host: host.trim(), user: username.trim(), port }}
          onRetry={backToTarget}
        />
        {status === 'failed' ? null : (
          <ModalFooter>
            {status === 'ready' ? (
              <AddNodeDone nodeId={provision.data?.node_id} onClose={onDone} />
            ) : (
              <Button type="button" variant="outline" onClick={onDone}>
                {t('wizard.ssh.closeKeepsProvisioning')}
              </Button>
            )}
          </ModalFooter>
        )}
      </>
    )
  }

  const header = (
    <StepHeader
      title={
        phase === 'verify' ? t('sshVerify.title') : t('wizard.ssh.connectTitle')
      }
      description={t('wizard.ssh.header')}
    />
  )

  if (phase === 'target') {
    return (
      <>
        {header}
        <div className="space-y-4">
          <PasteToFill
            label={t('paste.ssh.label')}
            accepts={t('paste.ssh.accepts')}
            placeholder="ssh root@203.0.113.9 -p 22"
            parse={parseSshTarget}
            explain={(text) => {
              const why = sshTargetProblem(text)
              return why ? t(`paste.ssh.refused.${why}`) : null
            }}
            fill={fillFromSsh}
          />
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
            <Field className="sm:col-span-2">
              <FieldLabel htmlFor="ssh-host">{t('wizard.ssh.host')}</FieldLabel>
              <Input
                id="ssh-host"
                autoComplete="off"
                value={host}
                onChange={(e) => setHost(e.target.value)}
                placeholder="192.0.2.10"
                className="font-mono text-xs"
                aria-invalid={hostIssue !== null}
              />
              {hostIssue ? (
                <FieldError>{t(`formChecks:${hostIssue}`)}</FieldError>
              ) : null}
            </Field>
            <Field>
              <FieldLabel htmlFor="ssh-port">{t('wizard.ssh.port')}</FieldLabel>
              <Input
                id="ssh-port"
                value={port}
                onChange={(e) => setPort(e.target.value.replace(/[^0-9]/g, ''))}
                className="font-mono text-xs"
                aria-invalid={!portValid}
              />
              {portValid ? null : (
                <FieldError>{t('wizard.ssh.portRange')}</FieldError>
              )}
            </Field>
          </div>
          {preflight.isError ? (
            <Alert variant="destructive">
              <TriangleAlertGlassIcon
                className="text-destructive"
                size="1.7em"
              />
              <AlertDescription>{preflight.error.message}</AlertDescription>
            </Alert>
          ) : null}
        </div>
        <ModalFooter
          status={
            <Button type="button" variant="ghost" onClick={onBack}>
              {t('wizard.ssh.back')}
            </Button>
          }
        >
          <Button
            type="button"

            disabled={
              host.trim() === '' ||
              hostIssue !== null ||
              !portValid ||
              preflight.isPending
            }
            onClick={() => {
              preflight.mutate(
                { host: host.trim(), port: portNumber },
                {
                  onSuccess: (res) => {
                    setHostKeys(res.host_keys)
                    setFingerprint(res.host_keys[0]?.fingerprint ?? '')
                    setConfirmed(false)
                    setPhase('verify')
                  },
                },
              )
            }}
          >
            {preflight.isPending
              ? t('sshVerify.verifying')
              : t('sshVerify.verifyButton')}
          </Button>
        </ModalFooter>
      </>
    )
  }

  if (phase === 'verify') {
    return (
      <>
        {header}
        <div>
          <SSHHostKeyVerify
            host={host.trim()}
            port={portNumber}
            keys={hostKeys}
            selected={fingerprint}
            onSelect={setFingerprint}
            confirmed={confirmed}
            onConfirmedChange={setConfirmed}
          />
        </div>
        <ModalFooter
          status={
            <Button type="button" variant="ghost" onClick={backToTarget}>
              {t('wizard.ssh.back')}
            </Button>
          }
        >
          <Button
            type="button"

            disabled={!confirmed || fingerprint === ''}
            onClick={() => setPhase('form')}
          >
            {t('sshVerify.continue')}
          </Button>
        </ModalFooter>
      </>
    )
  }

  const pinnedKey = hostKeys.find((k) => k.fingerprint === fingerprint)
  const nameValid = /^[a-z][a-z0-9-]*$/.test(name)
  const authValid =
    authMethod === 'key' ? privateKey.trim() !== '' : password !== ''
  const formValid =
    confirmed &&
    fingerprint !== '' &&
    username.trim() !== '' &&
    userIssue === null &&
    nameValid &&
    authValid &&
    controlPlaneAddr.trim() !== ''

  return (
    <>
      {header}
      <div className="space-y-4">
        <div className="flex items-center gap-2 rounded-lg bg-muted/40 p-2 text-xs ring-1 ring-foreground/10">
          <ShieldCheckGlassIcon className="size-5 shrink-0 text-primary" />
          <span className="min-w-0 flex-1 font-mono break-all">
            {host.trim()}:{portNumber}{' '}
            {t('sshVerify.pinned', {
              type: pinnedKey?.type ?? '',
              fingerprint,
            })}
          </span>
          <Button
            type="button"
            variant="ghost"
            size="sm"
            onClick={backToTarget}
          >
            {t('sshVerify.change')}
          </Button>
        </div>
        <Field>
          <FieldLabel htmlFor="ssh-username">
            {t('wizard.ssh.username')}
          </FieldLabel>
          <Input
            id="ssh-username"
            autoComplete="username"
            value={username}
            onChange={(e) => setUsername(e.target.value)}
            placeholder="root"
            className="font-mono text-xs"
          />
          <FieldDescription>{t('wizard.ssh.usernameHint')}</FieldDescription>
          {userIssue ? (
            <FieldError>{t(`formChecks:${userIssue}`)}</FieldError>
          ) : null}
        </Field>
        <div className="flex gap-2">
          <button
            type="button"
            onClick={() => setAuthMethod('key')}
            aria-pressed={authMethod === 'key'}
            data-selected={authMethod === 'key'}
            className={optionCardClass(
              authMethod === 'key',
              'flex flex-1 items-center justify-center gap-2 p-2 text-sm',
            )}
          >
            <KeyGlassIcon className="size-5" />
            {t('wizard.ssh.privateKey')}
            {authMethod === 'key' ? (
              <LiftCheck className="top-1.5 right-1.5" />
            ) : null}
          </button>
          <button
            type="button"
            onClick={() => setAuthMethod('password')}
            aria-pressed={authMethod === 'password'}
            data-selected={authMethod === 'password'}
            className={optionCardClass(
              authMethod === 'password',
              'flex flex-1 items-center justify-center gap-2 p-2 text-sm',
            )}
          >
            <KeyGlassIcon className="size-5" />
            {t('wizard.ssh.password')}
            {authMethod === 'password' ? (
              <LiftCheck className="top-1.5 right-1.5" />
            ) : null}
          </button>
        </div>
        {authMethod === 'key' ? (
          <>
            <Field>
              <FieldLabel htmlFor="ssh-key">
                {t('wizard.ssh.privateKey')}
              </FieldLabel>
              <Textarea
                id="ssh-key"
                value={privateKey}
                onChange={(e) => setPrivateKey(e.target.value)}
                placeholder="-----BEGIN OPENSSH PRIVATE KEY-----"
                className="min-h-28 font-mono text-xs"
              />
              <FieldDescription>
                {t('wizard.ssh.credentialHint')}
              </FieldDescription>
            </Field>
            <Field>
              <FieldLabel htmlFor="ssh-passphrase">
                {t('wizard.ssh.passphrase')}
              </FieldLabel>
              <Input
                id="ssh-passphrase"
                type="password"
                autoComplete="off"
                value={passphrase}
                onChange={(e) => setPassphrase(e.target.value)}
              />
            </Field>
          </>
        ) : (
          <Field>
            <FieldLabel htmlFor="ssh-password">
              {t('wizard.ssh.password')}
            </FieldLabel>
            <Input
              id="ssh-password"
              type="password"
              autoComplete="off"
              value={password}
              onChange={(e) => setPassword(e.target.value)}
            />
            <FieldDescription>
              {t('wizard.ssh.credentialHint')}
            </FieldDescription>
          </Field>
        )}
        <Field>
          <FieldLabel htmlFor="ssh-name">{t('wizard.ssh.name')}</FieldLabel>
          <Input
            id="ssh-name"
            value={name}
            onChange={(e) => setName(e.target.value)}
            placeholder="home-server"
            className="font-mono text-xs"
          />
          <FieldDescription>{t('wizard.ssh.nameHint')}</FieldDescription>
        </Field>
        <Field>
          <FieldLabel htmlFor="ssh-role">{t('wizard.ssh.role')}</FieldLabel>
          <Select
            value={role}
            onValueChange={(v) =>
              setRole((v as 'general' | 'build') ?? 'general')
            }
          >
            <SelectTrigger id="ssh-role" className="w-full">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="general">
                {t('wizard.ssh.roleGeneral')}
              </SelectItem>
              <SelectItem value="build">{t('wizard.ssh.roleBuild')}</SelectItem>
            </SelectContent>
          </Select>
        </Field>
        <Field>
          <FieldLabel htmlFor="ssh-cp-addr">
            {t('wizard.ssh.controlPlane')}
          </FieldLabel>
          <Input
            id="ssh-cp-addr"
            value={controlPlaneAddr}
            onChange={(e) => setControlPlaneAddr(e.target.value)}
            className="font-mono text-xs"
          />
          <FieldDescription>
            {t('wizard.ssh.controlPlaneHint')}
          </FieldDescription>
        </Field>
        {createProvision.isError ? (
          <Alert variant="destructive">
            <TriangleAlertGlassIcon className="text-destructive" size="1.7em" />
            <AlertDescription>{createProvision.error.message}</AlertDescription>
          </Alert>
        ) : null}
      </div>
      <ModalFooter
        status={
          <Button
            type="button"
            variant="ghost"
            onClick={() => setPhase('verify')}
          >
            {t('wizard.ssh.back')}
          </Button>
        }
      >
        <div className="min-w-0">
          <WizardStepFooter
            canContinue={formValid}
            pending={createProvision.isPending}
            reason={t('wizard.ssh.fillIn')}
            reasonId="ssh-connect-reason"
            continueLabel={
              createProvision.isPending
                ? t('wizard.ssh.connecting')
                : t('wizard.ssh.connectAction')
            }
            onContinue={() => {
              const auth =
                authMethod === 'key'
                  ? {
                      type: 'key' as const,
                      private_key: privateKey,
                      ...(passphrase ? { passphrase } : {}),
                    }
                  : { type: 'password' as const, password }
              createProvision.mutate(
                {
                  host: host.trim(),
                  port: portNumber,
                  username,
                  auth,
                  name,
                  role,
                  control_plane_addr: controlPlaneAddr,
                  host_key_fingerprint: fingerprint,
                },
                {
                  onSuccess: (created) => {
                    setProvisionId(created.id)
                    // Closing mid provisioning still marks it on the map.
                    map?.arrive(name)
                    setPhase('progress')
                  },
                },
              )
            }}
          />
        </div>
      </ModalFooter>
    </>
  )
}
