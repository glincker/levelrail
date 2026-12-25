import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { CopyButton } from '@/components/ui/copy-button'
import { Input } from '@/components/ui/input'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { toast } from '@/components/ui/toast'
import { useRootAnswer } from '../../hooks/useIsRoot'
import {
  useAddAgentAddress,
  useAgentAddresses,
  useForgetAgentAddress,
  type AgentAddresses,
  type AgentAddressServer,
  type AgentAddressState,
  type AgentOldAddress,
} from '../../queries/agentAddresses'
import { ApiError } from '../../lib/apiError'
import { HelpLink } from '../HelpLink'

const TONE = {
  current: 'success',
  old: 'warning',
  other: 'destructive',
  unknown_ip: 'outline',
  waiting: 'outline',
  offline: 'outline',
} as const satisfies Record<AgentAddressState, string>

export default function AgentAddressesPanel({
  agentAddr,
}: Readonly<{ agentAddr: string }>) {
  // The list is root only, so nobody else asks for it.
  const { root } = useRootAnswer()
  return root ? <AddressList agentAddr={agentAddr} /> : null
}

function AddressList({ agentAddr }: Readonly<{ agentAddr: string }>) {
  const { t } = useTranslation('agentAddresses')
  const { data, error, refetch } = useAgentAddresses(agentAddr)
  const [forgetting, setForgetting] = useState<AgentOldAddress | null>(null)
  if (error) {
    return (
      <p role="alert" className="text-sm text-destructive">
        {error.message}
      </p>
    )
  }
  if (!data || (data.servers.length === 0 && data.old.length === 0)) return null
  // A refusal means the list changed, so the dialog must show the new names before a retry.
  const showLatest = async (address: string) => {
    const latest = await refetch()
    setForgetting(latest.data?.old.find((o) => o.address === address) ?? null)
  }
  const moving = data.servers.filter((s) => s.state !== 'current')

  return (
    <section aria-label={t('title')} className="space-y-3">
      {data.old.map((old) => (
        <div
          key={old.address}
          className="flex flex-wrap items-center justify-between gap-2 text-sm"
        >
          <p className="min-w-0 flex-1 break-words">
            {old.using.length > 0
              ? t('using', { count: old.using.length, address: old.address })
              : old.unclear.length > 0
                ? t('unclear', {
                    count: old.unclear.length,
                    address: old.address,
                  })
                : t('unused', { address: old.address })}
          </p>
          <Button
            type="button"
            size="sm"
            variant="outline"
            aria-label={t('forgetLabel', { address: old.address })}
            onClick={() => setForgetting(old)}
          >
            {t('forget')}
          </Button>
        </div>
      ))}
      {data.servers.length > 0 && moving.length === 0 ? (
        <p className="text-sm text-muted-foreground">{t('allCurrent')}</p>
      ) : null}
      {moving.length > 0 ? (
        <ul className="space-y-2">
          {moving.map((s) => (
            <ServerRow key={s.id} server={s} list={data} />
          ))}
        </ul>
      ) : null}
      <AddForm />
      {forgetting ? (
        <ForgetDialog
          old={forgetting}
          onRefused={() => void showLatest(forgetting.address)}
          onClose={() => setForgetting(null)}
        />
      ) : null}
    </section>
  )
}

function ServerRow({
  server,
  list,
}: Readonly<{ server: AgentAddressServer; list: AgentAddresses }>) {
  const { t, i18n } = useTranslation('agentAddresses')
  const line = `${list.env_var}=${list.target ?? ''}`
  const seen = server.last_seen_at
    ? new Intl.DateTimeFormat(i18n.language, {
        dateStyle: 'medium',
        timeStyle: 'short',
      }).format(new Date(server.last_seen_at))
    : null
  return (
    <li className="space-y-1 rounded-md border p-2 text-sm">
      <div className="flex flex-wrap items-center gap-2">
        <span className="font-medium break-all">{server.name}</span>
        <Badge variant={TONE[server.state]}>{t(`state.${server.state}`)}</Badge>
        {server.address ? (
          <span className="font-mono text-xs break-all">{server.address}</span>
        ) : null}
      </div>
      {server.state === 'offline' ? (
        <p className="text-xs text-muted-foreground">
          {seen ? t('notSince', { when: seen }) : t('never')}
        </p>
      ) : null}
      {server.state === 'other' ? (
        <p className="text-xs text-destructive">{t('otherHint')}</p>
      ) : null}
      {server.state === 'waiting' || !list.target ? null : server.command ? (
        <CopyButton value={server.command} title={server.command}>
          {t('copy')}
          <span className="sr-only"> ({server.name})</span>
        </CopyButton>
      ) : (
        <p className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
          <span className="break-all">{t('manual', { line })}</span>
          <CopyButton
            value={line}
            aria-label={t('copyLabel', { name: server.name })}
          />
          <HelpLink
            path="/network-topology#changing-the-control-plane-address"
            label={t('help')}
          />
        </p>
      )}
    </li>
  )
}

function AddForm() {
  const { t } = useTranslation('agentAddresses')
  const add = useAddAgentAddress()
  const [open, setOpen] = useState(false)
  const [address, setAddress] = useState('')
  if (!open) {
    return (
      <Button
        type="button"
        size="sm"
        variant="ghost"
        onClick={() => setOpen(true)}
      >
        {t('addOpen')}
      </Button>
    )
  }
  const submit = (e: FormEvent) => {
    e.preventDefault()
    const host = address.trim()
    if (!host) return
    add.mutate(host, {
      onSuccess: () => {
        toast.add({ title: t('added', { address: host }), type: 'success' })
        setAddress('')
        setOpen(false)
      },
    })
  }
  return (
    <form onSubmit={submit} className="space-y-1">
      <label
        htmlFor="agent-old-address"
        className="text-xs text-muted-foreground"
      >
        {t('addHint')}
      </label>
      <div className="flex flex-wrap items-center gap-2">
        <Input
          id="agent-old-address"
          className="max-w-xs"
          value={address}
          onChange={(e) => setAddress(e.target.value)}
        />
        <Button
          type="submit"
          variant="outline"
          disabled={add.isPending || !address.trim()}
        >
          {t('add')}
        </Button>
      </div>
      {add.error ? (
        <p role="alert" className="text-sm text-destructive">
          {add.error.message}
        </p>
      ) : null}
    </form>
  )
}

function ForgetDialog({
  old,
  onRefused,
  onClose,
}: Readonly<{
  old: AgentOldAddress
  onRefused: () => void
  onClose: () => void
}>) {
  const { t } = useTranslation('agentAddresses')
  const forget = useForgetAgentAddress()
  const risky = old.using.length + old.unclear.length > 0
  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
      size="sm"
      title={t('dialog.title', { address: old.address })}
    >
      <div className="space-y-3 text-sm">
        <p>{risky ? t('dialog.risk') : t('dialog.safe')}</p>
        {old.using.length > 0 ? (
          <NameList label={t('dialog.using')} names={old.using} />
        ) : null}
        {old.unclear.length > 0 ? (
          <NameList label={t('dialog.unclear')} names={old.unclear} />
        ) : null}
        <p className="text-xs text-muted-foreground">{t('dialog.migration')}</p>
        {forget.error ? (
          <p role="alert" className="text-destructive">
            {forget.error.message}
          </p>
        ) : null}
        <ModalFooter>
          <Button type="button" variant="outline" onClick={onClose}>
            {t('dialog.cancel')}
          </Button>
          <Button
            type="button"
            variant={risky ? 'destructive' : 'default'}
            disabled={forget.isPending}
            onClick={() =>
              forget.mutate(old, {
                onError: (e) => {
                  if (e instanceof ApiError && e.status === 409) onRefused()
                },
                onSuccess: () => {
                  toast.add({
                    title: t('forgotten', { address: old.address }),
                    type: 'success',
                  })
                  onClose()
                },
              })
            }
          >
            {risky ? t('dialog.force') : t('forget')}
          </Button>
        </ModalFooter>
      </div>
    </ModalShell>
  )
}

function NameList({
  label,
  names,
}: Readonly<{ label: string; names: string[] }>) {
  return (
    <div>
      <p className="font-medium">{label}</p>
      <ul className="list-disc pl-5">
        {names.map((name) => (
          <li key={name} className="break-all">
            {name}
          </li>
        ))}
      </ul>
    </div>
  )
}

// ref: 752790ebcb17
