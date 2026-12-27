import { copyText } from '@/lib/clipboard'
import { LiftCheck } from '@/components/ui/lift-check'
import { optionCardClass } from '@/components/ui/option-card'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { classifySSHFailure } from './addNode/sshFailure'
import { CodeBlock } from '@/components/ui/code-block'
import { sshFailureHint, type SSHTarget } from '../lib/sshFailureHint'
import {
  CheckGlassIcon,
  CircleXGlassIcon,
  CopyGlassIcon,
  ShieldCheckGlassIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { FieldLabel } from '@/components/ui/field'
import type { SSHHostKey } from '../types/nodeSSHProvision'

const HOST_KEY_COMMAND = 'ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub'

// Plain words first, the raw reason underneath, one command to check it.
export function SSHFailureNotice({
  message,
  target,
  onRetry,
}: {
  message: string | undefined
  target?: SSHTarget
  onRetry: () => void
}) {
  const { t } = useTranslation('nodes')
  const tl = useUntypedNamespaceT('liftNode')
  const kind = classifySSHFailure(message ?? '')
  const hint = sshFailureHint(message, target)
  // The hint knows a few reasons (OS, CPU, systemd) the classifier does not.
  const summary =
    kind === 'other' && hint ? t(`sshFailure.${hint.kind}`) : tl(`ssh.${kind}`)
  return (
    <Alert variant="destructive">
      <CircleXGlassIcon className="text-tone-danger" size="1.4em" />
      <AlertDescription className="space-y-2">
        <p className="font-medium">{summary}</p>
        <p className="font-mono text-xs break-words text-muted-foreground">
          {message ?? t('sshFailure.fallback')}
        </p>
        {hint?.command ? (
          <>
            <p className="text-xs">{t('sshFailure.tryCommand')}</p>
            <CodeBlock code={hint.command} wrap wrapToggle={false} />
          </>
        ) : null}
        <Button type="button" variant="outline" size="sm" onClick={onRetry}>
          {tl('ssh.retry')}
        </Button>
      </AlertDescription>
    </Alert>
  )
}

// SSHHostKeyVerify shows the keys the credential-free preflight read and
// gates continuing on an explicit operator confirmation.
export function SSHHostKeyVerify({
  host,
  port,
  keys,
  selected,
  onSelect,
  confirmed,
  onConfirmedChange,
}: {
  host: string
  port: number
  keys: SSHHostKey[]
  selected: string
  onSelect: (fingerprint: string) => void
  confirmed: boolean
  onConfirmedChange: (confirmed: boolean) => void
}) {
  const { t } = useTranslation('nodes')
  const [copied, setCopied] = useState<string | null>(null)

  if (keys.length === 0) {
    return <p className="text-sm text-destructive">{t('sshVerify.noKeys')}</p>
  }

  return (
    <div className="space-y-4">
      <p className="text-sm text-muted-foreground">
        {t('sshVerify.description', { host, port })}
      </p>
      <fieldset className="space-y-2">
        <legend className="mb-2 text-sm font-medium">
          {t('sshVerify.keyLegend')}
        </legend>
        {keys.map((k) => (
          <label
            key={k.fingerprint}
            data-selected={selected === k.fingerprint}
            className={optionCardClass(
              selected === k.fingerprint,
              'flex cursor-pointer items-center gap-3 p-3 pr-9 has-focus-visible:outline-2 has-focus-visible:outline-offset-2 has-focus-visible:outline-state-accent',
            )}
          >
            {selected === k.fingerprint ? <LiftCheck /> : null}
            <input
              type="radio"
              name="ssh-host-key"
              value={k.fingerprint}
              checked={selected === k.fingerprint}
              onChange={() => {
                onSelect(k.fingerprint)
                onConfirmedChange(false)
              }}
              className="accent-primary"
            />
            <ShieldCheckGlassIcon className="size-5 shrink-0 text-muted-foreground" />
            <span className="min-w-0 flex-1">
              <span className="block text-xs text-muted-foreground">
                {k.type}
              </span>
              <code className="block font-mono text-xs break-all">
                {k.fingerprint}
              </code>
            </span>
            <Button
              type="button"
              variant="ghost"
              size="icon-sm"
              aria-label={
                copied === k.fingerprint
                  ? t('sshVerify.copied')
                  : t('sshVerify.copy')
              }
              onClick={(e) => {
                e.preventDefault()
                void copyText(k.fingerprint, () => {
                  setCopied(k.fingerprint)
                })
              }}
            >
              {copied === k.fingerprint ? (
                <CheckGlassIcon size="1.4em" />
              ) : (
                <CopyGlassIcon size="1.4em" />
              )}
            </Button>
          </label>
        ))}
      </fieldset>
      <div className="space-y-1">
        <p className="text-sm text-muted-foreground">
          {t('sshVerify.compareHint')}
        </p>
        <code className="block rounded-md bg-muted px-2 py-1 font-mono text-xs break-all">
          {HOST_KEY_COMMAND}
        </code>
      </div>
      <div className="flex items-start gap-2">
        <Checkbox
          id="ssh-host-key-confirm"
          checked={confirmed}
          onCheckedChange={(v) => onConfirmedChange(v === true)}
          className="mt-0.5"
        />
        <FieldLabel htmlFor="ssh-host-key-confirm" className="font-normal">
          {t('sshVerify.confirm')}
        </FieldLabel>
      </div>
    </div>
  )
}
