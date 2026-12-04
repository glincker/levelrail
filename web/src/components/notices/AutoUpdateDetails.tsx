import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { CopyGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { useCopyToClipboard } from '../../hooks/useCopyToClipboard'
import { cliSnippets } from '../../lib/cliSnippets'
import { updateSettingsQueryOptions } from '../../queries/updates'
import type { UpgradePolicy } from '../../queries/upgradeSchedule'

export function AutoUpdateDetails({ policy }: { policy: UpgradePolicy }) {
  const { t } = useTranslation('dashboard')
  const settings = useQuery({ ...updateSettingsQueryOptions(), retry: false })
  const { copy, copied } = useCopyToClipboard()
  const command = cliSnippets.updatesDisable()
  const schedule =
    policy.window_summary ??
    t('quiet.autoUpdate.cron', {
      cron: policy.window_cron,
      minutes: policy.window_duration_minutes,
    })
  const channel = settings.data?.channel
  return (
    <dl className="flex flex-wrap items-center gap-x-5 gap-y-1 text-xs">
      <div className="flex gap-1.5">
        <dt className="text-muted-foreground">
          {t('quiet.autoUpdate.window')}
        </dt>
        <dd className="text-foreground">{schedule}</dd>
      </div>
      {channel ? (
        <div className="flex gap-1.5">
          <dt className="text-muted-foreground">
            {t('quiet.autoUpdate.channel')}
          </dt>
          <dd className="text-foreground">{channel}</dd>
        </div>
      ) : null}
      <div className="flex min-w-0 items-center gap-1.5">
        <dt className="text-muted-foreground">
          {t('quiet.autoUpdate.turnOff')}
        </dt>
        <dd className="flex min-w-0 items-center gap-1">
          <code className="rounded bg-muted px-1.5 py-0.5 break-all text-foreground">
            {command}
          </code>
          <Button
            type="button"
            size="icon-sm"
            variant="ghost"
            aria-label={copied ? t('quiet.copied') : t('quiet.autoUpdate.copy')}
            onClick={() => {
              copy(command)
            }}
          >
            <CopyGlassIcon size="1.4em" aria-hidden="true" />
          </Button>
        </dd>
      </div>
    </dl>
  )
}

// ref: c4fef7b895b4
