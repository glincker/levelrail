import { useTranslation } from 'react-i18next'
import { CopyCommand } from '@/components/settings/CopyCommand'
import { useBrand } from '@/hooks/useBrand'

/** The command that reads the node agent's log on its host. */
export function AgentLogCommand() {
  const { t } = useTranslation('nodes')
  const brand = useBrand()
  const agent = `${brand.ShortName.toLowerCase()}-agent`
  return (
    <div className="min-w-0">
      <CopyCommand
        label={t('neverConnected.logs')}
        command={`journalctl -u ${agent} -n 50 || docker logs --tail 50 ${agent}`}
      />
    </div>
  )
}

// ref: 420e1cc0d6f6
