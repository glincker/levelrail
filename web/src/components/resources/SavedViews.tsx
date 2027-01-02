import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { BookmarkGlassIcon, TrashGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { LoadError } from '@/components/LoadError'
import { Skeleton } from '@/components/ui/skeleton'
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from '@/components/ui/popover'
import { toast } from '@/components/ui/toast'
import { parseView, serializeView } from '@/lib/resourceLinks'
import {
  useConsoleViews,
  useDeleteConsoleView,
  useSaveConsoleView,
  type ConsoleQuery,
} from '@/queries/resources'
import { ClipReveal } from '@/components/ui/ClipReveal'
import {
  SavedRemoveConfirm,
  type SavedItem,
} from '@/components/SavedRemoveConfirm'

export function SavedViews({
  current,
  onApply,
}: {
  current: ConsoleQuery
  onApply: (q: ConsoleQuery) => void
}) {
  const { t } = useTranslation('resources')
  const { data: views, error, isError, refetch } = useConsoleViews()
  const save = useSaveConsoleView()
  const remove = useDeleteConsoleView()
  const [name, setName] = useState('')
  const [doomed, setDoomed] = useState<SavedItem | null>(null)

  function saveCurrent() {
    const trimmed = name.trim()
    if (!trimmed) return
    save.mutate(
      { name: trimmed, query: serializeView(current) },
      {
        onSuccess: () => {
          setName('')
          toast.add({
            title: t('views.saved', { name: trimmed }),
            type: 'success',
          })
        },
        onError: (err) => toast.add({ title: err.message, type: 'error' }),
      },
    )
  }

  return (
    <>
      <SavedRemoveConfirm
        item={doomed}
        pending={remove.isPending}
        error={remove.error?.message}
        onCancel={() => {
          setDoomed(null)
          remove.reset()
        }}
        onConfirm={(id) =>
          remove.mutate(id, {
            onSuccess: () => {
              setDoomed(null)
              toast.add({ title: t('views.deleted'), type: 'success' })
            },
          })
        }
      />
      <Popover>
        <PopoverTrigger
          render={<Button type="button" size="sm" variant="outline" />}
        >
          <BookmarkGlassIcon size="1.4em" />
          {t('views.button')}
        </PopoverTrigger>
        <PopoverContent align="end" className="w-72 space-y-3">
          {isError && !views ? (
            <LoadError error={error} onRetry={() => void refetch()} />
          ) : !views ? (
            <Skeleton className="h-8 w-full" />
          ) : views.length === 0 ? (
            <p className="text-sm text-muted-foreground">{t('views.empty')}</p>
          ) : (
            <ul aria-label={t('views.label')} className="space-y-1">
              {views.map((v) => (
                <li key={v.id} className="flex items-center gap-1">
                  <Button
                    type="button"
                    size="sm"
                    variant="ghost"
                    className="min-w-0 flex-1 justify-start"
                    aria-label={t('views.apply', { name: v.name })}
                    onClick={() => onApply(parseView(v.query))}
                  >
                    <span className="truncate">
                      <ClipReveal text={v.name} />
                      {v.name}
                    </span>
                  </Button>
                  <Button
                    type="button"
                    size="icon-sm"
                    variant="ghost"
                    aria-label={t('views.delete', { name: v.name })}
                    onClick={() => setDoomed(v)}
                  >
                    <TrashGlassIcon size="1.4em" />
                  </Button>
                </li>
              ))}
            </ul>
          )}
          <form
            className="space-y-2 border-t border-border pt-3"
            onSubmit={(e) => {
              e.preventDefault()
              saveCurrent()
            }}
          >
            <p className="text-xs font-medium text-muted-foreground">
              {t('views.saveTitle')}
            </p>
            <Input
              value={name}
              maxLength={64}
              aria-label={t('views.namePlaceholder')}
              placeholder={t('views.namePlaceholder')}
              onChange={(e) => setName(e.target.value)}
            />
            <Button
              type="submit"
              size="sm"
              disabled={!name.trim() || save.isPending}
            >
              {t('views.save')}
            </Button>
          </form>
        </PopoverContent>
      </Popover>
    </>
  )
}
