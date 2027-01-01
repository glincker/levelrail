import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { TrashGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { LoadError } from '@/components/LoadError'
import { ListFilterInput } from '@/components/ListFilterInput'
import { useListFilter } from '@/components/useListFilter'
import { Input } from '@/components/ui/input'
import { toast } from '@/components/ui/toast'
import {
  useAddMailSuppression,
  useMailSuppressions,
  useRemoveMailSuppression,
} from '../../queries/mail'
import { TruncatedText } from '@/components/ui/TruncatedText'

const VISIBLE = 50

/** SuppressionCard shows the opt-out list that announcements honor, with add and remove. */
export function SuppressionCard() {
  const { t } = useTranslation('mail')
  const { data, error, refetch } = useMailSuppressions()
  const list = data ?? []
  const filter = useListFilter(list, (s) => s.email)
  const add = useAddMailSuppression()
  const remove = useRemoveMailSuppression()
  const [email, setEmail] = useState('')
  const [shown, setShown] = useState(VISIBLE)
  const [doomed, setDoomed] = useState<string | null>(null)

  return (
    <Card>
      <CardContent className="space-y-4">
        <div>
          <h2 className="text-sm font-medium">
            {t('audiences.suppressions.title')}
          </h2>
          <p className="text-sm text-muted-foreground">
            {t('audiences.suppressions.description')}
          </p>
        </div>
        <form
          className="flex flex-wrap gap-2"
          onSubmit={(e) => {
            e.preventDefault()
            add.mutate(email.trim(), {
              onSuccess: () => {
                setEmail('')
                toast.add({
                  title: t('audiences.suppressions.added'),
                  type: 'success',
                })
              },
              onError: (error) =>
                toast.add({ title: error.message, type: 'error' }),
            })
          }}
        >
          <Input
            type="email"
            aria-label={t('audiences.suppressions.add')}
            placeholder={t('audiences.suppressions.addPlaceholder')}
            value={email}
            className="max-w-72"
            onChange={(e) => setEmail(e.target.value)}
          />
          <Button
            type="submit"
            size="sm"
            variant="outline"
            disabled={email.trim() === '' || add.isPending}
            writeAction
          >
            {t('audiences.suppressions.add')}
          </Button>
        </form>
        {filter.filterable || filter.query ? (
          <ListFilterInput
            value={filter.query}
            onChange={filter.setQuery}
            matched={filter.shown.length}
          />
        ) : null}
        {error && !data ? (
          <LoadError error={error} onRetry={() => void refetch()} />
        ) : list.length === 0 ? (
          <p className="text-sm text-muted-foreground">
            {t('audiences.suppressions.empty')}
          </p>
        ) : (
          <ul className="divide-y divide-border rounded-lg border border-border">
            {filter.shown.slice(0, shown).map((s) => (
              <li
                key={s.email}
                className="flex items-center justify-between gap-2 px-3 py-2"
              >
                <div className="min-w-0">
                  <TruncatedText
                    as="p"
                    text={s.email}
                    className="truncate text-sm"
                  />
                  <p className="text-xs text-muted-foreground">{s.reason}</p>
                </div>
                <Button
                  type="button"
                  size="icon-sm"
                  variant="ghost"
                  aria-label={`${t('audiences.suppressions.remove')} ${s.email}`}
                  disabled={remove.isPending}
                  writeAction
                  onClick={() => setDoomed(s.email)}
                >
                  <TrashGlassIcon size="1.4em" />
                </Button>
              </li>
            ))}
          </ul>
        )}
        {filter.shown.length > shown ? (
          <Button
            type="button"
            variant="ghost"
            size="sm"
            onClick={() => setShown((n) => n + VISIBLE)}
          >
            +{filter.shown.length - shown}
          </Button>
        ) : null}
      </CardContent>
      <ConfirmDialog
        open={doomed !== null}
        onOpenChange={(open) => {
          if (!open) {
            setDoomed(null)
            remove.reset()
          }
        }}
        title={t('confirmUnsuppress.title', { email: doomed ?? '' })}
        description={t('confirmUnsuppress.description')}
        confirmLabel={t('audiences.suppressions.remove')}
        tone="destructive"
        pending={remove.isPending}
        error={remove.error?.message}
        onConfirm={() => {
          if (doomed === null) return
          remove.mutate(doomed, { onSuccess: () => setDoomed(null) })
        }}
      />
    </Card>
  )
}
