import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { NativeSelect } from '@/components/ui/native-select'
import { useAddOnCallOverride } from '../../queries/oncall'
import type { UserResource } from '../../queries/users'
import { overrideError } from '@/lib/oncallValidate'

// datetime-local value of now plus offset hours, in the viewer's zone.
function localInput(offsetHours: number): string {
  const d = new Date(Date.now() + offsetHours * 3_600_000)
  d.setMinutes(d.getMinutes() - d.getTimezoneOffset())
  return d.toISOString().slice(0, 16)
}

export function OverrideForm({
  scheduleId,
  memberIds,
  users,
  nameOf,
}: Readonly<{
  scheduleId: string
  memberIds: string[]
  users: UserResource[]
  nameOf: (id: string) => string
}>) {
  const { t } = useTranslation('oncall')
  const add = useAddOnCallOverride(scheduleId)
  const [userId, setUserId] = useState(memberIds[0] ?? '')
  const [starts, setStarts] = useState(() => localInput(0))
  const [ends, setEnds] = useState(() => localInput(8))
  const problem = overrideError(userId, starts, ends)
  const choices = [...new Set([...memberIds, ...users.map((u) => u.id)])]

  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (problem) return
    add.mutate({
      user_id: userId,
      starts_at: new Date(starts).toISOString(),
      ends_at: new Date(ends).toISOString(),
    })
  }

  return (
    <form
      onSubmit={submit}
      className="flex flex-wrap items-end gap-2"
      aria-label={t('addOverride')}
    >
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
      <label className="grid gap-1 text-xs text-muted-foreground">
        {t('from')}
        <Input
          type="datetime-local"
          value={starts}
          onChange={(e) => setStarts(e.target.value)}
          className="h-8 text-sm"
        />
      </label>
      <label className="grid gap-1 text-xs text-muted-foreground">
        {t('until')}
        <Input
          type="datetime-local"
          value={ends}
          onChange={(e) => setEnds(e.target.value)}
          className="h-8 text-sm"
        />
      </label>
      <Button
        type="submit"
        size="sm"
        disabled={problem !== null || add.isPending}
      >
        {add.isPending ? t('adding') : t('addOverride')}
      </Button>
      {problem === 'range' ? (
        <p role="alert" className="w-full text-xs text-destructive">
          {t('errors.range')}
        </p>
      ) : null}
      {add.isError ? (
        <p role="alert" className="w-full text-xs text-destructive">
          {add.error.message}
        </p>
      ) : null}
    </form>
  )
}

// ref: 2642341dabcc
