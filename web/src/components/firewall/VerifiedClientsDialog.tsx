import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import type { FwSettings, FwVerifiedClient } from '../../queries/firewallEdge'
import { isIpOrCidr } from './firewallRuleModel'

function split(text: string): string[] {
  return text.split(/[\s,]+/).filter((v) => v !== '')
}

/** Turns the form into an entry; addresses become ranges, everything else a DNS domain. */
function toClient(
  name: string,
  agent: string,
  proof: string,
): FwVerifiedClient | null {
  const values = split(proof)
  if (!name.trim() || agent.trim().length < 3 || values.length === 0)
    return null
  return {
    name: name.trim(),
    user_agent: agent.trim(),
    dns_suffixes: values.filter((v) => !isIpOrCidr(v)),
    ranges: values.filter(isIpOrCidr),
  }
}

/** VerifiedClientsDialog lists the good bots and monitors that skip challenges, and adds or removes your own. */
export function VerifiedClientsDialog({
  onClose,
  settings,
  pending,
  onSave,
}: {
  onClose: () => void
  settings: FwSettings
  pending: boolean
  onSave: (clients: FwVerifiedClient[]) => void
}) {
  const { t } = useTranslation('firewall')
  const [name, setName] = useState('')
  const [agent, setAgent] = useState('')
  const [proof, setProof] = useState('')
  const [invalid, setInvalid] = useState(false)
  const own = settings.verified_clients
  const full = own.length >= settings.max_verified_clients

  function add(e: FormEvent) {
    e.preventDefault()
    const client = toClient(name, agent, proof)
    setInvalid(client === null)
    if (client) onSave([...own, client])
  }

  const row = (c: FwVerifiedClient, index?: number) => (
    <li
      key={`${index ?? 'shipped'}-${c.name}`}
      className="flex items-center gap-3 py-2 text-sm"
    >
      <div className="min-w-0 flex-1">
        <p className="font-medium">{c.name}</p>
        <p className="font-mono text-xs break-all text-muted-foreground">
          {[c.user_agent, ...(c.dns_suffixes ?? []), ...(c.ranges ?? [])].join(
            ', ',
          )}
        </p>
      </div>
      {index === undefined ? (
        <span className="text-xs text-muted-foreground">
          {t('verified.shipped')}
        </span>
      ) : (
        <Button
          type="button"
          size="sm"
          variant="ghost"
          disabled={pending}
          aria-label={t('verified.removeFor', { name: c.name })}
          onClick={() => onSave(own.filter((_, i) => i !== index))}
        >
          {t('verified.remove')}
        </Button>
      )}
    </li>
  )

  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
      size="md"
      title={t('verified.title')}
      subtitle={t('verified.dialogHelp')}
      focusBody
    >
      <div className="grid gap-4">
        <form onSubmit={add} noValidate className="grid gap-2 sm:grid-cols-2">
          <Input
            aria-label={t('verified.name')}
            placeholder={t('verified.name')}
            value={name}
            onChange={(e) => setName(e.target.value)}
          />
          <Input
            aria-label={t('verified.agent')}
            placeholder={t('verified.agent')}
            value={agent}
            onChange={(e) => setAgent(e.target.value)}
          />
          <Input
            className="font-mono sm:col-span-2"
            aria-label={t('verified.proof')}
            placeholder="monitor.example.com, 203.0.113.0/24"
            value={proof}
            onChange={(e) => setProof(e.target.value)}
          />
          <p className="text-xs text-muted-foreground sm:col-span-2">
            {t('verified.proofHelp')}
          </p>
          {invalid ? (
            <p role="alert" className="text-xs text-destructive sm:col-span-2">
              {t('verified.invalid')}
            </p>
          ) : null}
          <Button
            type="submit"
            size="sm"
            className="justify-self-start"
            disabled={pending || full}
          >
            {t('verified.add')}
          </Button>
        </form>
        <ul className="divide-y">
          {own.map((c, i) => row(c, i))}
          {settings.default_verified_clients.map((c) => row(c))}
        </ul>
        <ModalFooter>
          <Button type="button" variant="outline" onClick={onClose}>
            {t('verified.done')}
          </Button>
        </ModalFooter>
      </div>
    </ModalShell>
  )
}
