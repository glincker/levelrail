import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { toast } from '@/components/ui/toast'
import { useActionFeedbackT } from '@/lib/useActionFeedbackT'
import {
  useRuntimeSettings,
  useSetRuntimeSetting,
} from '../../queries/runtimeSettings'
import type { RuntimeSetting } from '../../types/runtimeSettings'

function NumberRow({ setting }: { setting: RuntimeSetting }) {
  const { t } = useTranslation('https')
  const tf = useActionFeedbackT()
  const save = useSetRuntimeSetting()
  const [value, setValue] = useState(String(setting.value))
  const next = Number(value)
  const changed = value.trim() !== '' && next !== setting.value

  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (!changed) return
    // mutateAsync: the row remounts on the new value, which would drop a mutate callback.
    void save.mutateAsync({ key: setting.key, value: value.trim() }).then(
      () =>
        toast.add({
          title: tf('settingSaved', { name: setting.title }),
          type: 'success',
        }),
      () => {},
    )
  }

  return (
    <form onSubmit={submit} className="space-y-1">
      <Label htmlFor={setting.key} className="text-xs">
        {setting.title}
      </Label>
      <div className="flex gap-2">
        <Input
          id={setting.key}
          type="number"
          value={value}
          aria-describedby={`${setting.key}-help`}
          onChange={(e) => {
            setValue(e.target.value)
            save.reset()
          }}
        />
        <Button
          type="submit"
          size="sm"
          variant="outline"
          writeAction
          disabled={!changed || save.isPending}
        >
          {t('served.save')}
        </Button>
      </div>
      <p id={`${setting.key}-help`} className="text-xs text-muted-foreground">
        {setting.description}
      </p>
      {save.isError ? (
        <p role="alert" className="text-xs text-tone-danger">
          {save.error.message}
        </p>
      ) : null}
    </form>
  )
}

/** Numeric runtime settings edited where they matter, instead of on the settings page. */
export function RuntimeNumberSettings({ keys }: { keys: readonly string[] }) {
  const { data } = useRuntimeSettings(keys)
  return (
    <div className="mt-2 space-y-3">
      {(data?.settings ?? []).map((s) => (
        <NumberRow key={`${s.key}:${String(s.value)}`} setting={s} />
      ))}
    </div>
  )
}

// ref: a62e95c280f0
