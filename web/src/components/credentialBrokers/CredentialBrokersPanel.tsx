import { useId, useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { TrashGlassIcon } from '@thesvg/ui-react'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { Button } from '@/components/ui/button'
import { ConfirmAction } from '@/components/ui/confirm-action'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { useAbilities } from '@/hooks/useAbilities'
import {
  useCredentialBrokers,
  useDeleteCredentialBroker,
  useSetCredentialBroker,
} from './useCredentialBrokers'
import { ClipReveal } from '@/components/ui/ClipReveal'

const emptyForm = {
  name: '',
  upstream: '',
  header: 'Authorization',
  stored_key: '',
  value_prefix: '',
}

// Lists the routes that inject an app's key at the edge so the app never holds it.
export function CredentialBrokersPanel({ appName }: { appName: string }) {
  const { t } = useTranslation('credentialBrokers')
  const ids = useId()
  const { can } = useAbilities()
  const allowed = can('write:sensitive')
  const list = useCredentialBrokers(appName)
  const set = useSetCredentialBroker(appName)
  const del = useDeleteCredentialBroker(appName)
  const [form, setForm] = useState(emptyForm)

  const field = (key: keyof typeof emptyForm) => ({
    value: form[key],
    disabled: !allowed,
    onChange: (e: { target: { value: string } }) => {
      setForm((f) => ({ ...f, [key]: e.target.value }))
    },
  })
  const ready =
    form.name.trim() !== '' &&
    form.upstream.trim() !== '' &&
    form.header.trim() !== '' &&
    form.stored_key.trim() !== ''

  const onSubmit = (e: FormEvent) => {
    e.preventDefault()
    if (!allowed || !ready) return
    set.mutate(
      {
        name: form.name.trim(),
        upstream: form.upstream.trim(),
        header: form.header.trim(),
        stored_key: form.stored_key.trim(),
        ...(form.value_prefix === ''
          ? {}
          : { value_prefix: form.value_prefix }),
      },
      {
        onSuccess: () => {
          setForm(emptyForm)
        },
      },
    )
  }

  const routes = list.data ?? []

  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('title')}</CardTitle>
        <CardDescription>{t('description')}</CardDescription>
      </CardHeader>
      <CardContent className="space-y-3">
        {list.isPending ? (
          <p className="text-sm text-muted-foreground">{t('loading')}</p>
        ) : list.isError ? (
          <p role="alert" className="text-sm text-destructive">
            {list.error.message}
          </p>
        ) : routes.length === 0 ? (
          <p className="text-sm text-muted-foreground">{t('empty')}</p>
        ) : (
          <ul className="divide-y rounded-md border">
            {routes.map((r) => (
              <li
                key={r.name}
                className="flex flex-wrap items-center gap-x-4 gap-y-1 px-3 py-2 text-sm"
              >
                <span className="font-medium">{r.name}</span>
                <span className="min-w-0 flex-1 truncate font-mono text-xs text-muted-foreground">
                  <ClipReveal text={r.upstream} />
                  {r.upstream}
                </span>
                <span className="text-xs text-muted-foreground">
                  {t('rowMeta', { header: r.header, key: r.stored_key })}
                </span>
                {allowed ? (
                  <ConfirmAction
                    title={t('removeTitle', { name: r.name })}
                    consequences={[t('removeConsequence')]}
                    confirmLabel={t('remove')}
                    pending={del.isPending}
                    error={del.isError ? del.error.message : null}
                    onOpenChange={() => {
                      del.reset()
                    }}
                    onConfirm={(close) => {
                      del.mutate(r.name, { onSuccess: close })
                    }}
                    trigger={(open) => (
                      <Button
                        type="button"
                        variant="ghost"
                        size="sm"
                        aria-label={t('removeLabel', { name: r.name })}
                        onClick={open}
                      >
                        <TrashGlassIcon className="size-4" aria-hidden="true" />
                      </Button>
                    )}
                  />
                ) : null}
              </li>
            ))}
          </ul>
        )}

        <form
          onSubmit={onSubmit}
          aria-label={t('addTitle')}
          className="flex flex-wrap items-end gap-2"
        >
          <div className="flex w-full flex-col gap-1 sm:w-32">
            <Label htmlFor={`${ids}-name`}>{t('name')}</Label>
            <Input
              id={`${ids}-name`}
              placeholder={t('phName')}
              {...field('name')}
            />
          </div>
          <div className="flex w-full min-w-48 flex-1 flex-col gap-1">
            <Label htmlFor={`${ids}-up`}>{t('upstream')}</Label>
            <Input
              id={`${ids}-up`}
              placeholder={t('phUpstream')}
              {...field('upstream')}
            />
          </div>
          <div className="flex w-full flex-col gap-1 sm:w-36">
            <Label htmlFor={`${ids}-hdr`}>{t('header')}</Label>
            <Input id={`${ids}-hdr`} {...field('header')} />
          </div>
          <div className="flex w-full flex-col gap-1 sm:w-36">
            <Label htmlFor={`${ids}-key`}>{t('secret')}</Label>
            <Input
              id={`${ids}-key`}
              placeholder={t('phSecret')}
              {...field('stored_key')}
            />
          </div>
          <div className="flex w-full flex-col gap-1 sm:w-28">
            <Label htmlFor={`${ids}-pre`}>{t('prefix')}</Label>
            <Input
              id={`${ids}-pre`}
              placeholder={t('phPrefix')}
              {...field('value_prefix')}
            />
          </div>
          <Button
            type="submit"
            disabled={!allowed || !ready || set.isPending}
            className="w-full sm:w-auto"
          >
            {set.isPending ? t('saving') : t('add')}
          </Button>
        </form>
        {!allowed ? (
          <p className="text-xs text-muted-foreground">{t('needAbility')}</p>
        ) : null}
        {set.isError ? (
          <p role="alert" className="text-sm text-destructive">
            {set.error.message}
          </p>
        ) : null}
      </CardContent>
    </Card>
  )
}

// ref: 2a08f673b9ac
