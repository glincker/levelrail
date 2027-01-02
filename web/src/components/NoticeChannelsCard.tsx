import { useQuery } from '@tanstack/react-query'
import { BellRingGlassIcon } from '@thesvg/ui-react'
import { LoadError } from '@/components/LoadError'
import { SettingsSection } from '@/components/settingsKit/SettingsSection'
import { notificationChannelListQueryOptions } from '@/queries/notificationChannels'
import {
  useRuntimeSettings,
  useSetRuntimeSetting,
} from '@/queries/runtimeSettings'
import ChannelTestButton from './ChannelTestButton'
import { NoChannelsLink } from './NoChannelsLink'

interface NoticeChannelsCardProps {
  settingKey: string
  title: string
  description: string
  noChannels: string
}

/** Opt in channel picker backed by a runtime setting holding comma separated ids. */
export function NoticeChannelsCard({
  settingKey,
  title,
  description,
  noChannels,
}: NoticeChannelsCardProps) {
  const settings = useRuntimeSettings([settingKey])
  const channels = useQuery(notificationChannelListQueryOptions())
  const save = useSetRuntimeSetting()
  const failed = [settings, channels].find((q) => q.isError && !q.data)
  if (failed) {
    return (
      <LoadError error={failed.error} onRetry={() => void failed.refetch()} />
    )
  }
  const setting = settings.data?.settings.find((s) => s.key === settingKey)
  if (!setting) return null
  const chosen = String(setting.value).split(/[, ]+/).filter(Boolean)
  // Project channels never receive server messages.
  const serverWide = (channels.data ?? []).filter(
    (c) => !(c as { project_id?: string }).project_id,
  )
  const toggle = (id: string) =>
    save.mutate({
      key: settingKey,
      value: (chosen.includes(id)
        ? chosen.filter((c) => c !== id)
        : [...chosen, id]
      ).join(','),
    })

  return (
    <SettingsSection
      id={settingKey}
      icon={<BellRingGlassIcon className="size-4" />}
      title={title}
      description={description}
    >
      <div className="space-y-1 px-4 py-3 text-sm">
        {serverWide.length === 0 ? (
          <p className="text-muted-foreground">
            {noChannels} <NoChannelsLink />
          </p>
        ) : (
          serverWide.map((c) => (
            <div key={c.id} className="flex flex-wrap items-center gap-2">
              <label className="flex items-center gap-2">
                <input
                  type="checkbox"
                  checked={chosen.includes(c.id)}
                  disabled={save.isPending}
                  onChange={() => toggle(c.id)}
                />
                {c.name}
              </label>
              {chosen.includes(c.id) ? (
                <ChannelTestButton channelId={c.id} />
              ) : null}
            </div>
          ))
        )}
        {save.error ? (
          <p role="alert" className="text-destructive">
            {save.error.message}
          </p>
        ) : null}
      </div>
    </SettingsSection>
  )
}

// ref: 4cd5d971c874
