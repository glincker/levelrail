import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { CodeBlock, CommandBlock } from '@/components/ui/code-block'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Summary } from '@/components/ui/summary'
import { useBrand } from '../../hooks/useBrand'
import { AGENT_CLIENTS, buildClientConfig } from '../../lib/agentClients'
import {
  AGENT_MODES,
  AGENT_PRESETS,
  type AgentModeId,
  type AgentPreset,
} from '../../lib/agentConfig'
import { AgentAccessNotice } from '../agents/AgentAccessNotice'
import { AgentTokenStep } from '../agents/AgentTokenStep'
import {
  AgentWaitingStep,
  type IssuedAgentToken,
} from '../agents/AgentWaitingStep'
import { BrandTile } from '../BrandLogoBadge'
import { LogoTiles } from './LogoTiles'
import { MiniWizard } from './MiniWizard'

const STAGES = ['tool', 'access', 'connect'] as const
type Stage = (typeof STAGES)[number]

/** AgentStep connects an AI tool: which one, what it may do, then the command that adds it. */
export default function AgentStep() {
  const { t } = useTranslation(['onboarding', 'settings'])
  const { t: ta } = useTranslation('agentIdentities')
  const brand = useBrand()
  const [stage, setStage] = useState<Stage>('tool')
  const [client, setClient] = useState(AGENT_CLIENTS[0]!)
  const [presetId, setPresetId] = useState<AgentPreset['id']>('observer')
  const [mode, setMode] = useState<AgentModeId>('agent-core')
  const [issued, setIssued] = useState<IssuedAgentToken | null>(null)
  const preset =
    AGENT_PRESETS.find((p) => p.id === presetId) ?? AGENT_PRESETS[0]!
  const cli = brand.CLIBinaryName ?? `${brand.BinaryName}-cli`
  const index = STAGES.indexOf(stage)

  return (
    <MiniWizard
      title={t(`agent.${stage}`, { tool: client.label })}
      hint={stage === 'tool' ? undefined : t(`agent.${stage}Hint`)}
      index={index}
      count={STAGES.length}
      onBack={
        index > 0 ? () => setStage(STAGES[index - 1] ?? 'tool') : undefined
      }
    >
      {stage === 'tool' ? (
        <LogoTiles
          label={t('agent.tool')}
          onPick={(id) => {
            const next = AGENT_CLIENTS.find((c) => c.id === id)
            if (!next) return
            // A token is named after its tool, so another tool gets its own.
            if (next.id !== client.id) setIssued(null)
            setClient(next)
            setStage('access')
          }}
          tiles={AGENT_CLIENTS.map((c) => ({
            id: c.id,
            name: c.label,
            mark: <BrandTile name={c.icon} label={c.label} />,
          }))}
        />
      ) : null}
      {stage === 'access' ? (
        <div className="space-y-4">
          <AgentAccessNotice preset={preset.id} />
          <AgentTokenStep
            key={client.id}
            clientLabel={client.label}
            preset={preset}
            onPreset={setPresetId}
            issued={issued}
            onCreated={(created) => setIssued({ created, at: Date.now() })}
          />
          {issued ? (
            <Button type="button" onClick={() => setStage('connect')}>
              {t('agent.copied')}
            </Button>
          ) : null}
        </div>
      ) : null}
      {stage === 'connect' ? (
        <div className="space-y-4">
          <CommandBlock
            code={`${cli} mcp add ${client.id} --mode ${mode}`}
            label={t('settings:agentsPage.connector.command')}
          />
          <AgentWaitingStep issued={issued} />
          <details>
            <Summary className="text-sm">{t('agent.byHand')}</Summary>
            <div className="space-y-3 pt-3">
              <Select
                value={mode}
                onValueChange={(value) => {
                  const next = AGENT_MODES.find((m) => m.id === value)
                  if (next) setMode(next.id)
                }}
              >
                <SelectTrigger
                  aria-label={t('settings:agentsPage.connector.mode')}
                  className="w-44"
                >
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {AGENT_MODES.map((m) => (
                    <SelectItem key={m.id} value={m.id}>
                      {ta(`modes.${m.id}.label`)}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
              <CodeBlock
                code={buildClientConfig(client.id, {
                  serverKey: brand.ShortName.toLowerCase(),
                  binary: `${brand.BinaryName}-mcp`,
                  mode,
                  apiURL: window.location.origin,
                })}
                language={client.language}
                title={client.file}
                label={t('settings:agentsPage.connector.config')}
              />
            </div>
          </details>
        </div>
      ) : null}
    </MiniWizard>
  )
}

// ref: 2481f084d9d6
