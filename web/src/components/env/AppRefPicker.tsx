import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { useAddAppRef, useAppRefs } from '../../queries/appRefs'

export function AppRefPicker({ appName }: Readonly<{ appName: string }>) {
  const { t } = useTranslation('envEditor')
  const list = useAppRefs(appName)
  const add = useAddAppRef(appName)
  const [key, setKey] = useState('')
  const [choice, setChoice] = useState('')
  const options = (list.data?.targets ?? []).flatMap((target) => [
    ...(target.url ? [{ ref: `${target.app}.url`, value: target.url }] : []),
    ...(target.internal_url
      ? [{ ref: `${target.app}.internal_url`, value: target.internal_url }]
      : []),
  ])
  const refs = list.data?.refs ?? []

  if (options.length === 0 && refs.length === 0) return null

  return (
    <div className="space-y-2">
      <p className="text-sm font-medium">{t('appRefs.title')}</p>
      <form
        className="flex flex-wrap items-center gap-2"
        onSubmit={(e) => {
          e.preventDefault()
          if (!key || !choice) return
          add.mutate(
            { key, token: `\${apps.${choice}}` },
            {
              onSuccess: () => {
                setKey('')
                setChoice('')
              },
            },
          )
        }}
      >
        <Input
          aria-label={t('appRefs.name')}
          placeholder="API_URL"
          value={key}
          className="w-44 font-mono"
          onChange={(e) => {
            setKey(e.target.value)
          }}
        />
        <select
          aria-label={t('appRefs.target')}
          value={choice}
          className="h-8 max-w-full rounded-md border border-input bg-background px-2 text-sm"
          onChange={(e) => {
            setChoice(e.target.value)
          }}
        >
          <option value="">{t('appRefs.target')}</option>
          {options.map((o) => (
            <option key={o.ref} value={o.ref}>
              {o.ref} ({o.value})
            </option>
          ))}
        </select>
        <Button
          type="submit"
          size="sm"
          disabled={!key || !choice || add.isPending}
        >
          {t('appRefs.add')}
        </Button>
      </form>
      {add.error ? (
        <p role="alert" className="text-sm text-destructive">
          {add.error.message}
        </p>
      ) : null}
      {refs.length > 0 ? (
        <ul className="divide-y divide-border rounded-lg border border-border">
          {refs.map((r) => (
            <li key={`${r.key}.${r.app}.${r.field}`} className="p-2 text-sm">
              <p className="font-mono break-all">
                {r.key} = {r.app}.{r.field}
              </p>
              <p
                className={
                  r.error
                    ? 'text-xs text-destructive'
                    : 'text-xs break-all text-muted-foreground'
                }
              >
                {r.error ?? r.value}
              </p>
            </li>
          ))}
        </ul>
      ) : null}
    </div>
  )
}

// ref: 0da778bf7b36
