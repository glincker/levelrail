import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { formatNumber } from '@/lib/formatDate'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { CodeBlock, CommandBlock } from '@/components/ui/code-block'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { BrandIcon } from '@/components/BrandIcon'
import { Badge } from '@/components/ui/badge'
import { AgentCliSteps } from '../cli/AgentCliSteps'
import { McpInstallButton } from '../cli/McpInstallButton'
import { AGENT_CLIENTS, buildClientConfig } from '../../lib/agentClients'
import {
  AGENT_MODES,
  AGENT_PRESETS,
  type AgentModeId,
  type AgentPreset,
} from '../../lib/agentConfig'
import type { CreateTokenResponse } from '../../types/token'
import { AgentAccessNotice } from './AgentAccessNotice'
import { AgentTokenStep } from './AgentTokenStep'
import { AgentWaitingStep, type IssuedAgentToken } from './AgentWaitingStep'
import { Summary } from '@/components/ui/summary'

function StepTitle({ n, title }: Readonly<{ n: number; title: string }>) {
  return (
    <h3 className="flex items-center gap-2 text-sm font-semibold">
      <span
        aria-hidden="true"
        className="flex size-5 items-center justify-center rounded-full bg-tone-info-soft text-xs text-primary tabular-nums"
      >
        {n}
      </span>
      {title}
    </h3>
  )
}

export function AgentConnectCard({
  serverKey,
  binary,
  cli,
  apiURL,
  embedded = false,
}: Readonly<{
  serverKey: string
  binary: string
  cli: string
  apiURL: string
  /** Drops the card chrome and header when a settings section supplies them. */
  embedded?: boolean
}>) {
  const { t } = useTranslation('settings')
  const { t: tc } = useTranslation('common')
  const { t: ta } = useTranslation('agentIdentities')
  const { t: tw } = useTranslation('agentWay', { useSuspense: false })
  const n = (v: number) => formatNumber(v)
  const [client, setClient] = useState(AGENT_CLIENTS[0]!)
  const [mode, setMode] = useState<AgentModeId>('agent-core')
  const [presetId, setPresetId] = useState<AgentPreset['id']>('observer')
  const [issued, setIssued] = useState<IssuedAgentToken | null>(null)
  const preset =
    AGENT_PRESETS.find((p) => p.id === presetId) ?? AGENT_PRESETS[0]!

  const onCreated = (created: CreateTokenResponse) => {
    setIssued({ created, at: Date.now() })
  }

  const content = (
    <>
      <section className="space-y-2">
        <h3 className="flex flex-wrap items-center gap-2 text-sm font-semibold">
          {tw('cli.title')}
          <Badge variant="success">{tw('cli.badge')}</Badge>
        </h3>
        <p className="text-xs text-muted-foreground">{tw('cli.tradeoff')}</p>
        <AgentCliSteps cli={cli} serverUrl={apiURL} withSetup />
      </section>

      <div className="space-y-1 border-t border-border pt-4">
        <h3 className="flex flex-wrap items-center gap-2 text-sm font-semibold">
          {tw('mcp.title')}
          <Badge variant="outline">{tw('mcp.badge')}</Badge>
        </h3>
        <p className="text-xs text-muted-foreground">
          {tw('mcp.localBody', { binary })}
        </p>
      </div>

      <AgentAccessNotice preset={preset.id} />

      <section className="space-y-2">
        <StepTitle n={1} title={t('agentsPage.connector.client')} />
        <fieldset className="flex flex-wrap gap-2">
          <legend className="sr-only">
            {t('agentsPage.connector.client')}
          </legend>
          {AGENT_CLIENTS.map((c) => (
            <label
              key={c.id}
              className="flex cursor-pointer items-center gap-2 rounded-lg border border-border px-3 py-1.5 text-sm has-checked:border-state-accent has-checked:bg-state-selected has-focus-visible:ring-3 has-focus-visible:ring-ring/50"
            >
              <input
                type="radio"
                name="agent-client"
                className="sr-only"
                checked={client.id === c.id}
                onChange={() => {
                  setClient(c)
                }}
              />
              <BrandIcon name={c.icon} mono={c.mono} className="size-4" />
              {c.label}
            </label>
          ))}
        </fieldset>
      </section>

      <section className="space-y-2">
        <StepTitle n={2} title={t('agentsPage.connector.token')} />
        <AgentTokenStep
          key={client.id}
          clientLabel={client.label}
          preset={preset}
          onPreset={setPresetId}
          issued={issued}
          onCreated={onCreated}
        />
        <div className="flex flex-wrap items-center gap-2">
          <span className="text-sm text-muted-foreground">
            {t('agentsPage.connector.mode')}
          </span>
          <Select
            value={mode}
            onValueChange={(value) => {
              const next = AGENT_MODES.find((m) => m.id === value)
              if (next) setMode(next.id)
            }}
          >
            <SelectTrigger
              aria-label={t('agentsPage.connector.mode')}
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
        </div>
        <McpInstallButton
          client={client}
          input={{ serverKey, binary, mode, apiURL }}
        />
        <CodeBlock
          code={buildClientConfig(client.id, {
            serverKey,
            binary,
            mode,
            apiURL,
          })}
          language={client.language}
          title={client.file}
          label={t('agentsPage.connector.config')}
        />
        <p className="text-xs text-muted-foreground">
          {t('agentsPage.connector.orCli')}
        </p>
        <CommandBlock
          code={`${cli} mcp add ${client.id} --mode ${mode}`}
          label={t('agentsPage.connector.command')}
        />
        <details>
          <Summary className="text-sm text-muted-foreground">
            {t('agentsPage.connector.compare')}
          </Summary>
          <Table aria-label={tc('a11y.tables.agentConnect')}>
            <TableHeader>
              <TableRow>
                <TableHead>{t('agentsPage.connector.mode')}</TableHead>
                <TableHead>{t('agentsPage.connector.tools')}</TableHead>
                <TableHead>{t('agentsPage.connector.cost')}</TableHead>
                <TableHead>{t('agentsPage.connector.use')}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {AGENT_MODES.map((m) => (
                <TableRow key={m.id}>
                  <TableCell className="font-medium whitespace-normal text-foreground">
                    {ta(`modes.${m.id}.label`)}
                  </TableCell>
                  <TableCell className="whitespace-normal">
                    {m.tools === m.allTools
                      ? n(m.tools)
                      : ta('modes.atStart', {
                          start: n(m.tools),
                          all: n(m.allTools),
                        })}
                  </TableCell>
                  <TableCell className="whitespace-normal">
                    {m.tools === m.allTools
                      ? ta('modes.about', { tokens: n(m.tokens) })
                      : ta('modes.range', {
                          from: n(m.tokens),
                          to: n(m.allTokens),
                        })}
                  </TableCell>
                  <TableCell className="whitespace-normal text-muted-foreground">
                    {ta(`modes.${m.id}.hint`)}
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </details>
      </section>

      <section className="space-y-2">
        <StepTitle n={3} title={t('agentsPage.connector.connected')} />
        <AgentWaitingStep issued={issued} />
      </section>
    </>
  )
  if (embedded) return <div className="space-y-5 px-4 py-3">{content}</div>

  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('agentsPage.connector.title')}</CardTitle>
        <CardDescription>
          {t('agentsPage.connector.description')}
        </CardDescription>
      </CardHeader>
      <CardContent className="space-y-5">{content}</CardContent>
    </Card>
  )
}
