import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { CodeBlock } from '@/components/ui/code-block'
import { BrandIcon } from '@/components/BrandIcon'
import { useBrand } from '@/hooks/useBrand'
import {
  AGENT_CLIENTS,
  buildClientConfig,
  buildRemoteClientConfig,
} from '../../lib/agentClients'
import { useServerBase } from '../../lib/serverAddress'

// Windsurf has no print-config twin in the CLI, so the card lists the four clients the CLI prints.
const LISTED = AGENT_CLIENTS.filter((c) => c.id !== 'windsurf')

export function AgentListingCard() {
  const { t } = useTranslation('integrations')
  const brand = useBrand()
  const [client, setClient] = useState(LISTED[0]!)
  const serverKey = brand.ShortName.toLowerCase()
  const cli = brand.CLIBinaryName ?? `${brand.BinaryName}-cli`
  const { base: apiURL } = useServerBase()

  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('agentListing.title')}</CardTitle>
        <CardDescription>{t('agentListing.description')}</CardDescription>
      </CardHeader>
      <CardContent className="space-y-4">
        <fieldset className="flex flex-wrap gap-2">
          <legend className="sr-only">{t('agentListing.client')}</legend>
          {LISTED.map((c) => (
            <label
              key={c.id}
              className="flex cursor-pointer items-center gap-2 rounded-lg border border-border px-3 py-1.5 text-sm has-checked:border-state-accent has-checked:bg-state-selected has-focus-visible:ring-3 has-focus-visible:ring-ring/50"
            >
              <input
                type="radio"
                name="agent-listing-client"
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
        <div className="grid gap-4 lg:grid-cols-2">
          <div className="space-y-1">
            <h3 className="text-sm font-semibold">{t('agentListing.stdio')}</h3>
            <CodeBlock
              code={buildClientConfig(client.id, {
                serverKey,
                binary: `${brand.BinaryName}-mcp`,
                mode: 'agent-core',
                apiURL,
              })}
              language={client.language}
              title={client.file}
              label={t('agentListing.stdio')}
            />
          </div>
          <div className="space-y-1">
            <h3 className="text-sm font-semibold">{t('agentListing.http')}</h3>
            <CodeBlock
              code={buildRemoteClientConfig(client.id, serverKey, apiURL)}
              language={client.language}
              title={client.file}
              label={t('agentListing.http')}
            />
          </div>
        </div>
        <p className="text-xs text-muted-foreground">
          {t('agentListing.hint', { cli, client: client.id })}
        </p>
      </CardContent>
    </Card>
  )
}

// ref: 140a4a389d93
