import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { NativeSelect } from '@/components/ui/native-select'
import { useAbilities } from '@/hooks/useAbilities'
import {
  AGENT_ABILITIES,
  AGENT_CLIENT_KINDS,
  useCreateAgentIdentity,
  type AgentClientKind,
  type AgentTokenIssued,
} from '../../queries/agentIdentities'
import type { Ability } from '../../types/token'
import { AgentIssuedToken } from './AgentIssuedToken'

// Empty means the server's configured default lifetime.
const LIFETIME_CHOICES = ['', '7', '30', '90'] as const

export interface AgentPrefill {
  name: string
}

function toClientKind(value: string): AgentClientKind {
  return AGENT_CLIENT_KINDS.find((k) => k === value) ?? 'other'
}

function CreateForm({
  prefill,
  onIssued,
}: Readonly<{
  prefill: AgentPrefill | null
  onIssued: (issued: AgentTokenIssued) => void
}>) {
  const { t } = useTranslation('agentIdentities')
  const { can } = useAbilities()
  const create = useCreateAgentIdentity()
  const [client, setClient] = useState<AgentClientKind>('claude-code')
  const [name, setName] = useState(prefill?.name ?? t('client.claude-code'))
  const [days, setDays] = useState<string>('')
  const [abilities, setAbilities] = useState<Ability[]>(['read'])
  const [production, setProduction] = useState(false)
  const trimmed = name.trim()

  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (!trimmed || abilities.length === 0) return
    create.mutate(
      {
        name: trimmed,
        client_kind: client,
        abilities,
        ...(days ? { expires_in_days: Number(days) } : {}),
        ...(production ? { production: true } : {}),
      },
      {
        onSuccess: (issued) => {
          onIssued(issued)
          create.reset()
        },
      },
    )
  }

  return (
    <form onSubmit={submit} className="min-w-0 space-y-4">
      <div className="grid gap-3 sm:grid-cols-[1fr_auto_auto]">
        <div className="space-y-1">
          <Label htmlFor="agent-name">{t('create.name')}</Label>
          <Input
            id="agent-name"
            maxLength={64}
            value={name}
            onChange={(e) => {
              setName(e.target.value)
            }}
          />
        </div>
        <div className="flex flex-col gap-1">
          <Label htmlFor="agent-client">{t('create.client')}</Label>
          <NativeSelect
            id="agent-client"
            value={client}
            onChange={(e) => {
              const next = toClientKind(e.target.value)
              if (!prefill && trimmed === t(`client.${client}`)) {
                setName(t(`client.${next}`))
              }
              setClient(next)
            }}
          >
            {AGENT_CLIENT_KINDS.map((k) => (
              <option key={k} value={k}>
                {t(`client.${k}`)}
              </option>
            ))}
          </NativeSelect>
        </div>
        <div className="flex flex-col gap-1">
          <Label htmlFor="agent-days">{t('create.lifetime')}</Label>
          <NativeSelect
            id="agent-days"
            value={days}
            onChange={(e) => {
              setDays(e.target.value)
            }}
          >
            {LIFETIME_CHOICES.map((d) => (
              <option key={d || 'default'} value={d}>
                {d
                  ? t('create.days', { count: Number(d) })
                  : t('create.serverDefault')}
              </option>
            ))}
          </NativeSelect>
        </div>
      </div>
      <fieldset className="space-y-2">
        <legend className="text-sm font-medium">{t('create.abilities')}</legend>
        <div className="flex flex-wrap gap-x-4 gap-y-2">
          {AGENT_ABILITIES.map((a) => (
            <label key={a} className="flex items-center gap-2 text-sm">
              <Checkbox
                checked={abilities.includes(a)}
                disabled={!can(a) && !abilities.includes(a)}
                onCheckedChange={(next) => {
                  setAbilities((prev) =>
                    next ? [...prev, a] : prev.filter((x) => x !== a),
                  )
                }}
              />
              <code>{a}</code>
            </label>
          ))}
        </div>
        <p className="text-xs text-muted-foreground">
          {t('create.abilitiesHint')}
        </p>
      </fieldset>
      <label className="flex items-start gap-2 text-sm">
        <Checkbox
          className="mt-0.5"
          checked={production}
          onCheckedChange={(next) => {
            setProduction(next)
          }}
        />
        <span>
          <span className="block font-medium">{t('create.production')}</span>
          <span className="block text-xs text-muted-foreground">
            {t('create.productionHint')}
          </span>
        </span>
      </label>
      {create.isError ? (
        <Alert variant="destructive">
          <AlertDescription>{create.error.message}</AlertDescription>
        </Alert>
      ) : null}
      <DialogFooter>
        <Button
          type="submit"
          disabled={create.isPending || !trimmed || abilities.length === 0}
        >
          {create.isPending ? t('create.pending') : t('create.submit')}
        </Button>
      </DialogFooter>
    </form>
  )
}

export function CreateAgentIdentityDialog({
  open,
  prefill,
  cli,
  apiURL,
  onClose,
}: Readonly<{
  open: boolean
  prefill: AgentPrefill | null
  cli: string
  apiURL: string
  onClose: () => void
}>) {
  const { t } = useTranslation('agentIdentities')
  const [issued, setIssued] = useState<AgentTokenIssued | null>(null)
  const close = () => {
    setIssued(null)
    onClose()
  }
  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        if (!next) close()
      }}
    >
      <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-xl">
        <DialogHeader>
          <DialogTitle>
            {issued ? t('issued.title') : t('create.title')}
          </DialogTitle>
          <DialogDescription>
            {issued
              ? t('issued.description', { name: issued.agent.name })
              : t('create.description')}
          </DialogDescription>
        </DialogHeader>
        {issued ? (
          <AgentIssuedToken
            issued={issued}
            cli={cli}
            apiURL={apiURL}
            onDone={close}
          />
        ) : (
          <CreateForm prefill={prefill} onIssued={setIssued} />
        )}
      </DialogContent>
    </Dialog>
  )
}

// ref: f13de89a2412
