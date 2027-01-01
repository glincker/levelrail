import { useState } from 'react'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { LoadError } from '@/components/LoadError'
import { Checkbox } from '@/components/ui/checkbox'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Field, FieldDescription, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/switch'
import { useAbilities } from '../../hooks/useAbilities'
import {
  useCreateStatusSubPage,
  useDeleteStatusSubPage,
  useSetStatusSubPageComponents,
  useStatusComponents,
  useStatusSubPages,
  useUpdateStatusSubPage,
  type StatusComponent,
  type StatusSubPage,
} from '../../queries/statusPage'
import { Gate } from './Gate'
import { StatusSubPagePassword } from './StatusSubPagePassword'

function ErrorLine({ error }: { error: Error | null }) {
  return error ? (
    <p role="alert" className="text-sm text-destructive">
      {error.message}
    </p>
  ) : null
}

export function StatusSubPagesSection() {
  const { t } = useTranslation('statusPage')
  const pages = useStatusSubPages()
  const components = useStatusComponents()
  const list = pages.data ?? []

  return (
    <section className="space-y-3 border-t border-border pt-4">
      <h3 className="text-sm font-semibold">{t('subPages.heading')}</h3>
      <p className="text-sm text-muted-foreground">{t('subPages.intro')}</p>
      {pages.error || components.error ? (
        <LoadError
          error={pages.error ?? components.error}
          onRetry={() => {
            void pages.refetch()
            void components.refetch()
          }}
        />
      ) : null}
      {pages.data && list.length === 0 ? (
        <p className="text-sm text-muted-foreground">{t('subPages.empty')}</p>
      ) : null}
      {list.map((page) => (
        <SubPage
          key={page.id}
          page={page}
          components={components.data}
          taken={
            new Set(
              list
                .filter((p) => p.id !== page.id)
                .flatMap((p) => p.component_ids ?? []),
            )
          }
        />
      ))}
      {pages.data ? <AddSubPage /> : null}
    </section>
  )
}

function SubPage({
  page,
  components,
  taken,
}: {
  page: StatusSubPage
  components: StatusComponent[] | undefined
  taken: Set<string>
}) {
  const { t } = useTranslation('statusPage')
  const { can } = useAbilities()
  const update = useUpdateStatusSubPage()
  const move = useSetStatusSubPageComponents()
  const remove = useDeleteStatusSubPage()
  const [confirming, setConfirming] = useState(false)
  const [releasing, setReleasing] = useState<StatusComponent | null>(null)
  const mine = page.component_ids ?? []
  const assign = (componentIds: string[], onSuccess?: () => void) => {
    move.mutate({ id: page.id, componentIds }, { onSuccess })
  }
  // A mapping can outlive its component, which must not block the delete.
  const inUse = components?.some((c) => c.id && mine.includes(c.id)) ?? false
  const locked = !can('write')

  return (
    <div className="space-y-3 rounded-lg border border-border p-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="min-w-0">
          <TruncatedText
            as="p"
            text={page.title}
            className="text-sm font-medium"
          />
          <TruncatedText
            as="p"
            text={page.public_path}
            className="font-mono text-xs text-muted-foreground"
          />
        </div>
        <label className="flex items-center gap-2 text-sm">
          <Switch
            checked={page.enabled}
            disabled={locked || update.isPending}
            onCheckedChange={(enabled) => {
              update.mutate({ id: page.id, enabled })
            }}
          />
          {t('subPages.published')}
        </label>
      </div>
      <fieldset className="space-y-2">
        <legend className="mb-2 text-xs text-muted-foreground">
          {t('subPages.components', { title: page.title })}
        </legend>
        {components?.length === 0 ? (
          <p className="text-sm text-muted-foreground">
            {t('subPages.noComponents')}
          </p>
        ) : null}
        {components?.map((c) => {
          const id = c.id ?? ''
          const elsewhere = taken.has(id)
          return (
            <label key={id} className="flex items-center gap-2 text-sm">
              <Checkbox
                checked={mine.includes(id)}
                disabled={locked || elsewhere || move.isPending}
                onCheckedChange={(on) => {
                  // Unticking publishes its past incidents on the main page, so ask first.
                  if (on) assign([...mine, id])
                  else {
                    move.reset()
                    setReleasing(c)
                  }
                }}
              />
              {c.display_name}
              {elsewhere ? (
                <span className="text-xs text-muted-foreground">
                  ({t('subPages.elsewhere')})
                </span>
              ) : null}
            </label>
          )
        })}
      </fieldset>
      <ErrorLine error={update.error ?? move.error} />
      <StatusSubPagePassword page={page} />
      <Gate reason={locked ? t('perm.write') : null}>
        {({ disabled, describedBy }) => (
          <Button
            type="button"
            variant="outline"
            size="sm"
            disabled={disabled}
            aria-describedby={describedBy}
            onClick={() => {
              remove.reset()
              setConfirming(true)
            }}
          >
            {t('subPages.delete', { title: page.title })}
          </Button>
        )}
      </Gate>
      <ConfirmDialog
        open={releasing !== null}
        onOpenChange={(open) => {
          if (!open) setReleasing(null)
        }}
        title={t('subPages.releaseTitle', {
          name: releasing?.display_name,
        })}
        description={t('subPages.releaseBody', { title: page.title })}
        confirmLabel={t('subPages.releaseConfirm')}
        tone="destructive"
        pending={move.isPending}
        error={move.error?.message}
        onConfirm={() => {
          assign(
            mine.filter((x) => x !== releasing?.id),
            () => {
              setReleasing(null)
            },
          )
        }}
      />
      <ConfirmDialog
        open={confirming}
        onOpenChange={setConfirming}
        title={t('subPages.deleteTitle')}
        description={
          inUse
            ? t('subPages.deleteBlocked')
            : t('subPages.deleteBody', { title: page.title })
        }
        confirmLabel={t('subPages.deleteTitle')}
        tone="destructive"
        confirmDisabled={inUse}
        pending={remove.isPending}
        error={remove.error?.message}
        onConfirm={() => {
          remove.mutate(page.id, {
            onSuccess: () => {
              setConfirming(false)
            },
          })
        }}
      />
    </div>
  )
}

function AddSubPage() {
  const { t } = useTranslation('statusPage')
  const { can } = useAbilities()
  const create = useCreateStatusSubPage()
  const [slug, setSlug] = useState('')
  const [title, setTitle] = useState('')
  const ready = slug.trim() !== '' && title.trim() !== ''

  return (
    <form
      className="space-y-3"
      onSubmit={(e) => {
        e.preventDefault()
        if (!ready) return
        create.mutate(
          { slug: slug.trim(), title: title.trim() },
          {
            onSuccess: () => {
              setSlug('')
              setTitle('')
            },
          },
        )
      }}
    >
      <Field>
        <FieldLabel htmlFor="sp-sub-slug">{t('subPages.slug')}</FieldLabel>
        <Input
          id="sp-sub-slug"
          value={slug}
          onChange={(e) => {
            setSlug(e.target.value)
          }}
        />
        <FieldDescription>{t('subPages.slugHint')}</FieldDescription>
      </Field>
      <Field>
        <FieldLabel htmlFor="sp-sub-title">{t('subPages.title')}</FieldLabel>
        <Input
          id="sp-sub-title"
          value={title}
          onChange={(e) => {
            setTitle(e.target.value)
          }}
        />
      </Field>
      <ErrorLine error={create.error} />
      <Gate reason={can('write') ? null : t('perm.write')}>
        {({ disabled, describedBy }) => (
          <Button
            type="submit"
            size="sm"
            disabled={disabled || !ready || create.isPending}
            aria-describedby={describedBy}
          >
            {t('subPages.add')}
          </Button>
        )}
      </Gate>
    </form>
  )
}

// ref: 8d1e492bd7c0
