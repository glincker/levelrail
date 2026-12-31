import { useId, useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { TrashGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Skeleton } from '@/components/ui/skeleton'
import { toast } from '@/components/ui/toast'
import { useAddAppLink, useAppLinks, useRemoveAppLink } from './useAppLinks'

export function AppLinksPanel({ appName }: { appName: string }) {
  const { t } = useTranslation('appLinks')
  const ids = useId()
  const links = useAppLinks(appName)
  const add = useAddAppLink(appName)
  const remove = useRemoveAppLink(appName)
  const [label, setLabel] = useState('')
  const [url, setUrl] = useState('')
  const [removing, setRemoving] = useState<{ id: number; label: string }>()

  const list = links.data?.links ?? []
  const max = links.data?.max ?? 0
  const full = max > 0 && list.length >= max
  const badUrl = url !== '' && !url.startsWith('https://')

  const onError = (err: Error) =>
    toast.add({ title: err.message, type: 'error' })

  const onSubmit = (e: FormEvent) => {
    e.preventDefault()
    if (badUrl || full || label.trim() === '' || url === '') return
    add.mutate(
      { label: label.trim(), url: url.trim() },
      {
        onSuccess: () => {
          setLabel('')
          setUrl('')
          toast.add({ title: t('added'), type: 'success' })
        },
        onError,
      },
    )
  }

  return (
    <Card>
      <CardHeader className="flex-row items-center justify-between gap-2">
        <CardTitle>{t('title')}</CardTitle>
        {links.data ? (
          <span className="text-xs text-muted-foreground">
            {t('count', { count: list.length, max })}
          </span>
        ) : null}
      </CardHeader>
      <CardContent className="space-y-3">
        {links.isPending ? (
          <Skeleton className="h-8 w-full" />
        ) : links.isError ? (
          <p role="alert" className="text-sm text-destructive">
            {t('loadError')}
          </p>
        ) : list.length === 0 ? (
          <p className="text-sm text-muted-foreground">{t('empty')}</p>
        ) : (
          <ul className="flex flex-wrap gap-2">
            {list.map((l) => (
              <li
                key={l.id}
                className="flex items-center gap-1 rounded-md border border-border py-0.5 pl-2 pr-0.5 text-sm"
              >
                <a
                  href={l.url}
                  target="_blank"
                  rel="noopener noreferrer"
                  className="max-w-48 truncate hover:underline"
                >
                  {l.label}
                </a>
                <Button
                  type="button"
                  size="icon"
                  variant="ghost"
                  className="size-7"
                  aria-label={t('remove', { label: l.label })}
                  disabled={remove.isPending}
                  onClick={() => setRemoving(l)}
                >
                  <TrashGlassIcon className="size-4" />
                </Button>
              </li>
            ))}
          </ul>
        )}
        <ConfirmDialog
          open={!!removing}
          onOpenChange={(open) => {
            if (!open) setRemoving(undefined)
          }}
          title={t('removeTitle', { label: removing?.label ?? '' })}
          description={t('removeBody')}
          confirmLabel={t('removeConfirm')}
          tone="destructive"
          pending={remove.isPending}
          onConfirm={() => {
            if (!removing) return
            remove.mutate(removing.id, {
              onSuccess: () => {
                setRemoving(undefined)
                toast.add({ title: t('removed'), type: 'success' })
              },
              onError,
            })
          }}
        />
        <form
          onSubmit={onSubmit}
          className="flex flex-wrap items-end gap-2"
          noValidate
        >
          <div className="w-36 space-y-1">
            <Label htmlFor={`${ids}-label`}>{t('labelLabel')}</Label>
            <Input
              id={`${ids}-label`}
              value={label}
              maxLength={60}
              placeholder={t('labelPlaceholder')}
              onChange={(e) => setLabel(e.target.value)}
            />
          </div>
          <div className="min-w-48 flex-1 space-y-1">
            <Label htmlFor={`${ids}-url`}>{t('urlLabel')}</Label>
            <Input
              id={`${ids}-url`}
              type="url"
              value={url}
              placeholder={t('urlPlaceholder')}
              aria-invalid={badUrl}
              aria-describedby={badUrl || full ? `${ids}-hint` : undefined}
              onChange={(e) => setUrl(e.target.value)}
            />
          </div>
          <Button
            type="submit"
            size="sm"
            disabled={
              add.isPending ||
              full ||
              badUrl ||
              label.trim() === '' ||
              url === ''
            }
          >
            {t('add')}
          </Button>
          {badUrl || full ? (
            <p id={`${ids}-hint`} className="w-full text-xs text-destructive">
              {badUrl ? t('notHttps') : t('limitReached')}
            </p>
          ) : null}
        </form>
      </CardContent>
    </Card>
  )
}

// ref: 2bfa0d1346a5
