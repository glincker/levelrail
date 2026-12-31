import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { WandGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { toast } from '@/components/ui/toast'
import { Badge } from '@/components/ui/badge'
import {
  useAlertTemplates,
  useApplyAlertTemplate,
  type AlertProfile,
} from '../queries/alertSetup'
import { useAlertRules } from '../queries/alerts'
import { useNotificationChannelsOptional } from '../queries/notificationChannels'
import { NoChannelsLink } from '@/components/NoChannelsLink'

const PROFILES: AlertProfile[] = ['web', 'worker', 'database']

// One click creates a sensible rule set for the app type. Rules that already
// exist by name are skipped server side, so it is safe to press twice.
export function AlertTemplatePicker({
  appName,
  channelId,
}: {
  appName: string
  channelId?: string
}) {
  const { t } = useTranslation('alertSetup')
  const [profile, setProfile] = useState<AlertProfile>('web')
  const apply = useApplyAlertTemplate(appName)
  const channels = useNotificationChannelsOptional()
  const channel = channelId ?? channels.data?.[0]?.id
  const templates = useAlertTemplates()
  const existing = useAlertRules(appName)
  const rules = templates.data?.find((p) => p.profile === profile)?.rules ?? []
  const names = new Set(
    Array.isArray(existing.data) ? existing.data.map((r) => r.name) : [],
  )

  async function onApply() {
    try {
      const res = await apply.mutateAsync({ profile, channel_id: channel })
      const count = res.created.length
      const skipped = res.skipped.length
      toast.add({
        title:
          count === 0
            ? t('template.allExist')
            : skipped > 0
              ? t('template.createdSkipped', { count, skipped })
              : t('template.created', { count }),
        description: channel ? undefined : t('template.noChannel'),
        type: 'success',
      })
    } catch (err) {
      toast.add({
        title: err instanceof Error ? err.message : t('template.failed'),
        type: 'error',
      })
    }
  }

  return (
    <div className="flex flex-wrap items-center gap-2">
      <Select
        value={profile}
        onValueChange={(v) => setProfile(v as AlertProfile)}
      >
        <SelectTrigger aria-label={t('template.profile')} className="w-36">
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          {PROFILES.map((p) => (
            <SelectItem key={p} value={p}>
              {t(`template.${p}`)}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
      <Button
        type="button"
        variant="outline"
        disabled={apply.isPending}
        onClick={() => void onApply()}
        title={t(`template.${profile}Hint`)}
      >
        <WandGlassIcon size="1.4em" />
        {apply.isPending ? t('template.applying') : t('template.apply')}
      </Button>
      {!channel && channels.data?.length === 0 ? (
        <p className="basis-full text-xs text-muted-foreground">
          <NoChannelsLink />
        </p>
      ) : null}
      {templates.isError ? (
        <p className="basis-full text-xs text-muted-foreground">
          {t('template.listFailed')}
        </p>
      ) : null}
      {rules.length > 0 ? (
        <ul
          aria-label={t('template.rules')}
          className="basis-full space-y-1 text-xs"
        >
          {rules.map((r) => (
            <li key={r.name} className="flex flex-wrap items-center gap-2">
              <span className="font-medium">{r.name}</span>
              {r.description ? (
                <span className="text-muted-foreground">{r.description}</span>
              ) : null}
              {names.has(r.name) ? (
                <Badge variant="muted">{t('template.exists')}</Badge>
              ) : null}
            </li>
          ))}
        </ul>
      ) : null}
    </div>
  )
}
