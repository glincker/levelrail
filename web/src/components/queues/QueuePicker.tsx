import { useTranslation } from 'react-i18next'
import { Label } from '@/components/ui/label'
import { NativeSelect } from '@/components/ui/native-select'
import { useAppQueues } from '../../queries/appQueues'
import { queueRef } from './queueRef'
import { stateKey } from './stateKey'

/** Picks one of the queues the app really has, and shows how full it is now. */
export function QueuePicker({
  appName,
  id,
  value,
  onChange,
}: Readonly<{
  appName: string
  id: string
  value: string
  onChange: (ref: string) => void
}>) {
  const { t } = useTranslation('appQueues')
  const query = useAppQueues(appName)
  const databases = query.data ?? []
  const options = databases.flatMap((d) =>
    d.queues.map((q) => ({
      ref: queueRef(d.name, q.prefix, q.name),
      label: `${d.name} / ${q.name}`,
      queue: q,
    })),
  )
  const chosen = options.find((o) => o.ref === value)
  return (
    <div className="space-y-1.5">
      <Label htmlFor={id}>{t('picker.label')}</Label>
      <NativeSelect
        id={id}
        value={value}
        onChange={(e) => {
          onChange(e.target.value)
        }}
      >
        <option value="">{t('picker.choose')}</option>
        {options.map((o) => (
          <option key={o.ref} value={o.ref}>
            {o.label}
          </option>
        ))}
        {value && !chosen ? <option value={value}>{value}</option> : null}
      </NativeSelect>
      {chosen ? (
        <p className="text-xs text-muted-foreground">
          {t('count.waiting', { value: chosen.queue.waiting ?? t('unknown') })}
          {', '}
          {t('count.active', { value: chosen.queue.active ?? t('unknown') })}
        </p>
      ) : null}
      {query.isError ? (
        <p role="alert" className="text-xs wrap-anywhere text-destructive">
          {query.error.message}
        </p>
      ) : null}
      {databases
        .filter((d) => d.state !== 'ok')
        .map((d) => (
          <p key={d.name} className="text-xs wrap-anywhere">
            {d.name}: {t(`state.${stateKey(d.state)}`)}
          </p>
        ))}
      {query.data && options.length === 0 ? (
        <p className="text-xs text-muted-foreground">{t('picker.none')}</p>
      ) : null}
    </div>
  )
}

// ref: 0c958d4aee14
