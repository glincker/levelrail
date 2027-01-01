import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { CodeBlock } from '@/components/ui/code-block'
import { McpInstallButton } from './McpInstallButton'
import { AGENT_CLIENTS, buildClientConfig } from '../../lib/agentClients'

export function McpSetupPanel({
  serverKey,
  binary,
  apiURL,
}: Readonly<{ serverKey: string; binary: string; apiURL: string }>) {
  const { t } = useTranslation('agentWay', { useSuspense: false })
  const [client, setClient] = useState(AGENT_CLIENTS[0]!)
  return (
    <div className="min-w-0 space-y-3">
      <div
        role="group"
        aria-label={t('mcp.client')}
        className="flex flex-wrap gap-1.5"
      >
        {AGENT_CLIENTS.map((c) => (
          <Button
            key={c.id}
            type="button"
            size="xs"
            variant={c.id === client.id ? 'secondary' : 'ghost'}
            aria-pressed={c.id === client.id}
            onClick={() => {
              setClient(c)
            }}
          >
            {c.label}
          </Button>
        ))}
      </div>
      <section className="space-y-1.5">
        <h3 className="text-sm font-semibold">{t('mcp.localTitle')}</h3>
        <p className="text-xs text-muted-foreground">
          {t('mcp.localBody', { binary })}
        </p>
        <McpInstallButton
          client={client}
          input={{ serverKey, binary, mode: 'agent-core', apiURL }}
        />
        <CodeBlock
          code={buildClientConfig(client.id, {
            serverKey,
            binary,
            mode: 'agent-core',
            apiURL,
          })}
          language={client.language}
          title={client.file}
          label={t('mcp.localLabel')}
        />
      </section>
    </div>
  )
}

// ref: 09dcbd524451
