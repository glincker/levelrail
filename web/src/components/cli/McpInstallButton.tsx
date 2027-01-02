import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { BrandIcon } from '@/components/BrandIcon'
import { buildInstallURL, type AgentClient } from '../../lib/agentClients'
import type { McpConfigInput } from '../../lib/agentConfig'

export function McpInstallButton({
  client,
  input,
}: Readonly<{ client: AgentClient; input: McpConfigInput }>) {
  const { t } = useTranslation('agentWay', { useSuspense: false })
  const href = buildInstallURL(client.id, input)
  if (!href) return null
  return (
    <div className="flex flex-wrap items-center gap-2">
      <Button
        variant="outline"
        size="sm"
        render={<a href={href} />}
        nativeButton={false}
      >
        <BrandIcon name={client.icon} mono={client.mono} className="size-4" />
        {t('mcp.install', { client: client.label })}
      </Button>
      <span className="text-xs text-muted-foreground">
        {t('mcp.installNote')}
      </span>
    </div>
  )
}

// ref: 7bfcb71761d6
