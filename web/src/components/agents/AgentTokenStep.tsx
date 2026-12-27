import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { CommandBlock } from '@/components/ui/code-block'
import { Input } from '@/components/ui/input'
import { useCreateToken } from '../../queries/tokens'
import {
  AGENT_PRESETS,
  AGENT_TOKEN_ENV,
  type AgentPreset,
} from '../../lib/agentConfig'
import type { CreateTokenResponse } from '../../types/token'
import type { IssuedAgentToken } from './AgentWaitingStep'

export function AgentTokenStep({
  clientLabel,
  preset,
  onPreset,
  issued,
  onCreated,
}: Readonly<{
  clientLabel: string
  preset: AgentPreset
  onPreset: (id: AgentPreset['id']) => void
  issued: IssuedAgentToken | null
  onCreated: (created: CreateTokenResponse) => void
}>) {
  const { t } = useTranslation('settings')
  const { t: ta } = useTranslation('agentIdentities')
  const [name, setName] = useState(clientLabel)
  const create = useCreateToken()
  const trimmed = name.trim()

  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (!trimmed) return
    create.mutate(
      { name: trimmed, abilities: preset.abilities, agent: { name: trimmed } },
      { onSuccess: onCreated },
    )
  }

  return (
    <div className="space-y-2">
      <form onSubmit={submit} className="flex flex-wrap items-center gap-2">
        <Input
          aria-label={t('agentsPage.connector.agentName')}
          className="w-44"
          maxLength={64}
          value={name}
          onChange={(e) => {
            setName(e.target.value)
          }}
        />
        <fieldset className="flex flex-wrap gap-2">
          <legend className="sr-only">{t('agentsPage.connector.scope')}</legend>
          {AGENT_PRESETS.map((p) => (
            <label
              key={p.id}
              className="cursor-pointer rounded-lg border border-border px-3 py-1.5 text-sm has-checked:border-state-accent has-checked:bg-state-selected has-focus-visible:ring-3 has-focus-visible:ring-ring/50"
            >
              <input
                type="radio"
                name="connector-preset"
                className="sr-only"
                checked={preset.id === p.id}
                onChange={() => {
                  onPreset(p.id)
                }}
              />
              {ta(`presets.${p.id}.label`)}
            </label>
          ))}
        </fieldset>
        <Button type="submit" disabled={create.isPending || !trimmed}>
          {create.isPending
            ? t('agentsPage.connector.creating')
            : t('agentsPage.connector.create')}
        </Button>
      </form>
      <p className="text-xs text-muted-foreground">
        {ta(`presets.${preset.id}.hint`)} ({preset.abilities.join(', ')})
      </p>
      {create.isError ? (
        <Alert variant="destructive">
          <AlertDescription>{create.error.message}</AlertDescription>
        </Alert>
      ) : null}
      {issued ? (
        <>
          <p className="text-sm">{t('agentsPage.connector.once')}</p>
          <CommandBlock
            secret
            code={`export ${AGENT_TOKEN_ENV}=${issued.created.token}`}
            label={t('agentsPage.connector.exportLabel')}
          />
        </>
      ) : null}
    </div>
  )
}

// ref: 96822852816a
