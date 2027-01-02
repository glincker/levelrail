import { useState, type FormEvent, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { PlusGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Field, FieldError } from '@/components/ui/field'
import { BetaBadge } from './BetaBadge'
import { EnableClusterSetting } from './EnableClusterSetting'
import { AgentManifestStep, type AgentManifest } from './AgentManifestStep'
import {
  isAgentDisabled,
  isAgentImageUnset,
  useConnectAgentCluster,
} from '../../queries/clusters'
import { useRuntimeSettings } from '../../queries/runtimeSettings'
import type { AgentConnectInput } from '../../types/clusters'

// Mirror the server patterns so a typo is caught before a cluster row is created.
const NAME_RE = /^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$/
const NAMESPACE_RE = /^[a-z0-9]([-a-z0-9]{0,61}[a-z0-9])?$/
const ADDR_RE = /^[A-Za-z0-9.-]+:\d{1,5}$|^\[[0-9A-Fa-f:]+\]:\d{1,5}$/

export const AGENT_SETTING = 'k8s.cluster_agent_enabled'
export const SETTINGS_HREF = '/settings/security-runtime'

type Problem = 'disabled' | 'imageUnset' | 'other'

function parseNamespaces(text: string): string[] {
  return text.split(/[\s,]+/).filter((s) => s !== '')
}

export function AgentConnectForm({
  existing,
  modeSwitch,
}: Readonly<{ existing: readonly string[]; modeSwitch: ReactNode }>) {
  const { t } = useTranslation('clusters')
  const connect = useConnectAgentCluster()
  const settings = useRuntimeSettings([AGENT_SETTING])
  const [name, setName] = useState('')
  const [namespaces, setNamespaces] = useState('')
  const [clusterRead, setClusterRead] = useState(false)
  const [writes, setWrites] = useState(false)
  const [addr, setAddr] = useState('')
  const [manifest, setManifest] = useState<AgentManifest | null>(null)
  const [error, setError] = useState<{ kind: Problem; text: string } | null>(
    null,
  )

  // Unknown settings (a non-root reader) leave the decision to the server.
  const settingOff =
    settings.data !== undefined &&
    settings.data.settings.find((s) => s.key === AGENT_SETTING)?.value !== true

  const nsList = parseNamespaces(namespaces)
  const nsBad = nsList.some((ns) => !NAMESPACE_RE.test(ns))
  const addrBad = addr.trim() !== '' && !ADDR_RE.test(addr.trim())
  const taken = existing.includes(name)
  const nameValid = NAME_RE.test(name) && !taken
  const canSubmit =
    nameValid && !nsBad && !addrBad && !settingOff && !connect.isPending

  function submit(e: FormEvent) {
    e.preventDefault()
    if (!canSubmit) return
    const input: AgentConnectInput = {
      name,
      kind: 'agent',
      ...(nsList.length > 0 ? { namespaces: nsList } : {}),
      ...(clusterRead ? { cluster_read: true } : {}),
      ...(writes ? { writes: true } : {}),
      ...(addr.trim() !== '' ? { control_plane_addr: addr.trim() } : {}),
    }
    setError(null)
    connect.mutate(input, {
      onSuccess: (res) => {
        setManifest({
          name: res.name,
          manifest: res.manifest,
          expiresAt: res.join_token_expires_at,
        })
        setName('')
        setNamespaces('')
        setClusterRead(false)
        setWrites(false)
        setAddr('')
      },
      onError: (err) => {
        setError({
          kind: isAgentDisabled(err)
            ? 'disabled'
            : isAgentImageUnset(err)
              ? 'imageUnset'
              : 'other',
          text: err.message,
        })
      },
      // Drop the mutation, and the manifest in its data, as soon as it settles.
      onSettled: () => {
        connect.reset()
      },
    })
  }

  if (manifest) {
    return (
      <AgentManifestStep
        manifest={manifest}
        onClose={() => {
          setManifest(null)
        }}
      />
    )
  }

  return (
    <form
      onSubmit={submit}
      aria-label={t('agent.title')}
      autoComplete="off"
      className="flex flex-col gap-3 rounded-lg border border-border bg-card p-3"
    >
      <div className="flex flex-wrap items-end gap-3">
        <h2 className="mr-auto flex items-center gap-2 text-sm font-semibold">
          {t('agent.title')}
          <BetaBadge />
        </h2>
        {modeSwitch}
      </div>
      <p role="note" className="text-xs text-muted-foreground">
        {t('agent.imageNotPublished')}
      </p>

      {settingOff ? (
        <p role="status" className="text-sm text-muted-foreground">
          {t('agent.off')}{' '}
          <a href={SETTINGS_HREF} className="underline underline-offset-2">
            {t('agent.settingsLink')}
          </a>
        </p>
      ) : null}

      {settingOff || error?.kind === 'disabled' ? (
        <EnableClusterSetting setting={AGENT_SETTING} />
      ) : null}

      <div className="grid gap-3 md:grid-cols-[minmax(0,12rem)_1fr]">
        <Field className="gap-1">
          <Label htmlFor="agent-name">{t('connect.name')}</Label>
          <Input
            id="agent-name"
            value={name}
            autoComplete="off"
            aria-invalid={name !== '' && !nameValid}
            onChange={(e) => {
              setName(e.target.value)
            }}
          />
          {taken ? (
            <FieldError className="text-xs">
              {t('connect.nameTaken')}
            </FieldError>
          ) : null}
        </Field>
        <div className="flex flex-col gap-1">
          <Label htmlFor="agent-namespaces">{t('agent.namespaces')}</Label>
          <Input
            id="agent-namespaces"
            value={namespaces}
            autoComplete="off"
            spellCheck={false}
            placeholder={t('agent.namespacesPlaceholder')}
            aria-invalid={nsBad}
            onChange={(e) => {
              setNamespaces(e.target.value)
            }}
          />
          <p
            className={
              nsBad
                ? 'text-xs text-destructive'
                : 'text-xs text-muted-foreground'
            }
          >
            {nsBad ? t('agent.namespacesInvalid') : t('agent.namespacesHint')}
          </p>
        </div>
      </div>

      <div className="flex flex-col gap-1">
        <Label htmlFor="agent-addr">{t('agent.controlPlaneAddr')}</Label>
        <Input
          id="agent-addr"
          value={addr}
          autoComplete="off"
          spellCheck={false}
          placeholder={t('agent.controlPlaneAddrPlaceholder')}
          aria-invalid={addrBad}
          onChange={(e) => {
            setAddr(e.target.value)
          }}
        />
        <p
          className={
            addrBad
              ? 'text-xs text-destructive'
              : 'text-xs text-muted-foreground'
          }
        >
          {addrBad
            ? t('agent.controlPlaneAddrInvalid')
            : t('agent.controlPlaneAddrHint')}
        </p>
      </div>

      <div className="flex flex-col gap-2">
        <label
          htmlFor="agent-cluster-read"
          className="flex items-center gap-2 text-sm"
        >
          <Checkbox
            id="agent-cluster-read"
            checked={clusterRead}
            onCheckedChange={(checked) => {
              setClusterRead(checked === true)
            }}
          />
          {t('agent.clusterRead')}
        </label>
        <div className="flex flex-col gap-1">
          <label
            htmlFor="agent-writes"
            className="flex items-center gap-2 text-sm"
          >
            <Checkbox
              id="agent-writes"
              checked={writes}
              onCheckedChange={(checked) => {
                setWrites(checked === true)
              }}
            />
            {t('agent.writes')}
          </label>
          <p className="text-xs text-muted-foreground">
            {t('agent.writesHint')}
          </p>
        </div>
      </div>

      {error ? (
        <div role="alert" className="text-sm text-destructive">
          <p>
            {error.kind === 'disabled'
              ? t('agent.disabled')
              : error.kind === 'imageUnset'
                ? t('agent.imageUnset')
                : error.text}
          </p>
          {error.kind !== 'other' ? (
            <p className="text-xs text-muted-foreground">
              {error.kind === 'disabled'
                ? t('agent.disabledHint')
                : t('agent.imageUnsetHint')}{' '}
              <a href={SETTINGS_HREF} className="underline underline-offset-2">
                {t('agent.settingsLink')}
              </a>
            </p>
          ) : null}
        </div>
      ) : null}

      <div className="flex justify-end">
        <Button type="submit" size="sm" disabled={!canSubmit}>
          <PlusGlassIcon size="1.2em" aria-hidden="true" />
          {connect.isPending ? t('connect.pending') : t('agent.submit')}
        </Button>
      </div>
    </form>
  )
}
