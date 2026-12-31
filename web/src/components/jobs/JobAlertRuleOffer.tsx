import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { toast } from '@/components/ui/toast'
import { labelOf } from '@/lib/labelOf'
import { defaultChoiceOf, rememberChoice } from '../../hooks/useDefaultChoice'
import { useAlertRules, useCreateAlertRule } from '../../queries/alerts'
import { useNotificationChannelsOptional } from '../../queries/notificationChannels'
import { CHANNEL_KIND_LABEL } from '../notificationChannelKind'

// "Alert on failure" only marks the job: nothing is sent without a job_failing rule.
export default function JobAlertRuleOffer({ appName }: { appName: string }) {
  const { t } = useTranslation('jobs')
  const rules = useAlertRules(appName)
  const channels = useNotificationChannelsOptional()
  const create = useCreateAlertRule(appName)
  const [channelId, setChannelId] = useState('')

  // Hidden until both reads succeed, so a caller without access sees nothing.
  if (!rules.data || !channels.data) return null
  if (rules.data.some((r) => r.kind === 'job_failing')) return null

  const list = channels.data
  const selected =
    channelId || defaultChoiceOf('jobAlert', list) || list[0]?.id || ''

  function createRule() {
    create.mutate(
      {
        name: t('guards.alertRule.name'),
        kind: 'job_failing',
        channel_id: selected,
        enabled: true,
      },
      {
        onSuccess: () => {
          rememberChoice('jobAlert', selected)
          toast.add({ title: t('guards.alertRule.created'), type: 'success' })
        },
      },
    )
  }

  return (
    <div className="space-y-2 rounded-md border border-border p-3">
      <p className="text-sm">{t('guards.alertRule.missing')}</p>
      {list.length === 0 ? (
        <a
          href="/settings/notification-channels"
          className="text-sm underline underline-offset-4"
        >
          {t('guards.alertRule.addChannel')}
        </a>
      ) : (
        <div className="flex flex-wrap items-center gap-2">
          <Select
            value={selected}
            onValueChange={(value) => {
              setChannelId(value ?? '')
            }}
          >
            <SelectTrigger
              className="w-56"
              aria-label={t('guards.alertRule.channel')}
            >
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {list.map((c) => (
                <SelectItem key={c.id} value={c.id}>
                  {c.name} ({labelOf(CHANNEL_KIND_LABEL, c.kind)})
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
          <Button
            type="button"
            size="sm"
            disabled={create.isPending}
            onClick={createRule}
          >
            {t('guards.alertRule.create')}
          </Button>
        </div>
      )}
      {create.isError ? (
        <p role="alert" className="text-sm text-destructive">
          {create.error.message}
        </p>
      ) : null}
    </div>
  )
}

// ref: 3b953a440b8d
