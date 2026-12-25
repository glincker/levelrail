import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { NativeSelect } from '@/components/ui/native-select'
import { toast } from '@/components/ui/toast'
import { useTestExistingNotificationChannel } from '../../queries/notificationChannels'
import type { OnCallSchedule } from '../../queries/oncall'
import {
  useCoverOnCall,
  useOnCallCheck,
  type OnCallSpan,
  type OnCallVerdict,
} from '../../queries/oncallCheck'
import type { UserResource } from '../../queries/users'

const TONE = {
  reaches: 'success',
  late: 'warning',
  nobody: 'destructive',
} as const satisfies Record<OnCallVerdict, string>

type Props = Readonly<{
  schedule: OnCallSchedule
  users: UserResource[]
  nameOf: (id: string) => string
  canWrite: boolean
}>

export default function ReachCheck({
  schedule,
  users,
  nameOf,
  canWrite,
}: Props) {
  const { t, i18n } = useTranslation('oncallCheck')
  const check = useOnCallCheck(schedule)
  const test = useTestExistingNotificationChannel()
  const [covering, setCovering] = useState<OnCallSpan | null>(null)
  const report = check.data
  if (check.isError) {
    return (
      <p role="alert" className="text-xs text-destructive">
        {check.error.message}
      </p>
    )
  }
  if (!report || !Array.isArray(report.spans)) return null

  const when = new Intl.DateTimeFormat(i18n.language, {
    dateStyle: 'medium',
    timeStyle: 'short',
  })

  return (
    <section aria-label={t('title')} className="space-y-2">
      <Badge variant={TONE[report.verdict]}>
        {t(`verdict.${report.verdict}`)}
      </Badge>
      {report.spans.length > 0 ? (
        <ul className="grid gap-2">
          {report.spans.map((span) => (
            <li
              key={span.from}
              className="flex flex-wrap items-center gap-2 rounded-md border p-2 text-sm"
            >
              <div className="min-w-48 flex-1">
                <p className="font-medium">
                  {t('span', {
                    from: when.format(new Date(span.from)),
                    until: when.format(new Date(span.until)),
                    verdict: t(`verdict.${span.verdict}`),
                  })}
                </p>
                <ul className="text-xs text-muted-foreground">
                  {span.issues.map((issue) => (
                    <li key={`${issue.code}-${issue.step ?? 0}`}>
                      {t(`issue.${issue.code}`, {
                        step: issue.step,
                        name: nameOf(issue.user_id ?? ''),
                        channel: issue.channel || issue.channel_id,
                      })}
                    </li>
                  ))}
                </ul>
              </div>
              {canWrite
                ? [
                    ...new Set(
                      span.issues
                        .filter((i) => i.code === 'channel_failing')
                        .map((i) => i.channel_id ?? ''),
                    ),
                  ].map((id) => (
                    <Button
                      key={id}
                      type="button"
                      size="sm"
                      variant="outline"
                      disabled={test.isPending}
                      onClick={() =>
                        test.mutate(id, {
                          onSuccess: () => {
                            toast.add({ title: t('testSent'), type: 'success' })
                            void check.refetch()
                          },
                          onError: (e) =>
                            toast.add({ title: e.message, type: 'error' }),
                        })
                      }
                    >
                      {t('test')}
                    </Button>
                  ))
                : null}
              {canWrite &&
              span.verdict !== 'reaches' &&
              schedule.members.length > 0 ? (
                <Button
                  type="button"
                  size="sm"
                  onClick={() => setCovering(span)}
                >
                  {t('cover')}
                </Button>
              ) : null}
            </li>
          ))}
        </ul>
      ) : null}
      {covering ? (
        <CoverDialog
          schedule={schedule}
          span={covering}
          users={users}
          nameOf={nameOf}
          when={when}
          onClose={() => setCovering(null)}
        />
      ) : null}
    </section>
  )
}

function CoverDialog({
  schedule,
  span,
  users,
  nameOf,
  when,
  onClose,
}: Readonly<{
  schedule: OnCallSchedule
  span: OnCallSpan
  users: UserResource[]
  nameOf: (id: string) => string
  when: Intl.DateTimeFormat
  onClose: () => void
}>) {
  const { t } = useTranslation('oncallCheck')
  const cover = useCoverOnCall(schedule.id)
  const choices = [
    ...new Set([
      ...schedule.members.map((m) => m.user_id),
      ...users.map((u) => u.id),
    ]),
  ].filter(
    (id) =>
      id !== span.user_id &&
      !span.issues.some((i) => i.code === 'person_removed' && i.user_id === id),
  )
  const [userId, setUserId] = useState(choices[0] ?? '')
  const channel = schedule.members.find((m) => m.user_id === userId)?.channel_id
  const reachable = Boolean(channel || schedule.default_channel_id)

  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (!userId || !reachable) return
    // An existing override wins a tie on the start time, so begin a second later.
    const tied = schedule.overrides.some(
      (o) => Date.parse(o.starts_at) === Date.parse(span.from),
    )
    const starts = Date.parse(span.from) + (tied ? 1000 : 0)
    cover.mutate(
      {
        user_id: userId,
        channel_id: channel,
        starts_at: new Date(starts).toISOString(),
        ends_at: span.until,
      },
      {
        onSuccess: () => {
          toast.add({ title: t('covered'), type: 'success' })
          onClose()
        },
      },
    )
  }

  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
      size="sm"
      title={t('coverTitle', { name: schedule.name })}
    >
      <form onSubmit={submit} className="space-y-3">
        <p className="text-sm">
          {t('coverPlan', {
            from: when.format(new Date(span.from)),
            until: when.format(new Date(span.until)),
            current: span.user_id ? nameOf(span.user_id) : t('noOne'),
          })}
        </p>
        <label className="grid gap-1 text-xs text-muted-foreground">
          {t('person')}
          <NativeSelect
            value={userId}
            onChange={(e) => setUserId(e.target.value)}
            className="h-8 text-sm"
          >
            {choices.map((id) => (
              <option key={id} value={id}>
                {nameOf(id)}
              </option>
            ))}
          </NativeSelect>
        </label>
        {userId && !reachable ? (
          <p role="alert" className="text-xs text-destructive">
            {t('noChannelFor', { name: nameOf(userId) })}
          </p>
        ) : null}
        {cover.isError ? (
          <p role="alert" className="text-xs text-destructive">
            {cover.error.message}
          </p>
        ) : null}
        <ModalFooter>
          <Button type="button" variant="outline" onClick={onClose}>
            {t('cancel')}
          </Button>
          <Button
            type="submit"
            disabled={!userId || !reachable || cover.isPending}
          >
            {cover.isPending ? t('covering') : t('cover')}
          </Button>
        </ModalFooter>
      </form>
    </ModalShell>
  )
}

// ref: 28ae02cc9c3b
