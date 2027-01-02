import { useTranslation } from 'react-i18next'
import { useState } from 'react'
import {
  ArrowLeftGlassIcon,
  PlugGlassIcon,
  SearchGlassIcon,
} from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import {
  DialogDescription,
  DialogTitle,
  DialogTrigger,
} from '@/components/ui/dialog'
import {
  ModalFooter,
  ModalHeader,
  ModalShell,
} from '@/components/ui/modal-shell'
import { Field, FieldDescription, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Skeleton } from '@/components/ui/skeleton'
import { toast } from '@/components/ui/toast'
import {
  useAttachAppIntegration,
  useIntegrationCatalog,
} from '../queries/appIntegrations'
import type { IntegrationCatalogEntry } from '../types/appIntegrations'
import { BrandLogoBadge } from './BrandLogoBadge'
import { logoIdForIntegration } from '../lib/brandLogos'

function matchesSearch(entry: IntegrationCatalogEntry, query: string): boolean {
  if (!query) return true
  return (
    entry.name.toLowerCase().includes(query) ||
    entry.description.toLowerCase().includes(query) ||
    entry.key.toLowerCase().includes(query)
  )
}

function defaultFieldValues(
  entry: IntegrationCatalogEntry,
): Record<string, string> {
  const defaults: Record<string, string> = {}
  for (const field of entry.env_vars) {
    if (field.default) {
      defaults[field.name] = field.default
    }
  }
  return defaults
}

// Two-step browse-then-configure dialog: search the catalog
// (internal/integrations, GET /api/v1/integrations), pick one, fill in
// its required field(s), attach. Mirrors BrowseTemplatesFields' own
// search-grid shape for a different, per-app-not-per-deploy catalog.
export function AttachIntegrationDialog({
  appName,
  attachedKeys,
  onAttached,
}: {
  appName: string
  /** Catalog keys already attached, filtered out of the browse grid. */
  attachedKeys: string[]
  onAttached?: () => void
}) {
  const { t } = useTranslation('panelCopy')
  const [open, setOpen] = useState(false)
  const [search, setSearch] = useState('')
  const [selected, setSelected] = useState<IntegrationCatalogEntry | null>(null)
  const [fieldValues, setFieldValues] = useState<Record<string, string>>({})
  const [fieldErrors, setFieldErrors] = useState<string[]>([])
  const catalogQuery = useIntegrationCatalog()
  const attach = useAttachAppIntegration(appName)

  function handleOpenChange(next: boolean) {
    setOpen(next)
    if (!next) {
      setSearch('')
      setSelected(null)
      setFieldValues({})
      setFieldErrors([])
      attach.reset()
    }
  }

  function handleSelect(entry: IntegrationCatalogEntry) {
    setSelected(entry)
    setFieldValues(defaultFieldValues(entry))
    setFieldErrors([])
  }

  function handleSubmit() {
    if (!selected) return
    const missing = selected.env_vars.filter(
      (field) => field.required && !fieldValues[field.name]?.trim(),
    )
    if (missing.length > 0) {
      setFieldErrors(
        missing.map((field) => t('integration.required', { name: field.name })),
      )
      return
    }
    setFieldErrors([])
    attach.mutate(
      { integration_key: selected.key, fields: fieldValues },
      {
        onSuccess: () => {
          toast.add({
            title: t('integration.attachedTitle'),
            description: t('integration.attachedDescription', {
              name: selected.name,
              app: appName,
            }),
            type: 'success',
          })
          handleOpenChange(false)
          onAttached?.()
        },
        onError: (error) => {
          toast.add({
            title: t('integration.failed'),
            description: error.message,
            type: 'error',
          })
        },
      },
    )
  }

  const catalog = (catalogQuery.data ?? []).filter(
    (entry) => !attachedKeys.includes(entry.key),
  )
  const normalizedSearch = search.trim().toLowerCase()
  const filtered = catalog.filter((entry) =>
    matchesSearch(entry, normalizedSearch),
  )

  return (
    <ModalShell
      open={open}
      onOpenChange={handleOpenChange}
      size="md"
      trigger={
        <DialogTrigger render={<Button type="button" size="sm" />}>
          <PlugGlassIcon className="size-5" aria-hidden="true" />
          {t('integration.attach')}
        </DialogTrigger>
      }
      focusBody
    >
      <div className="grid gap-4">
        <ModalHeader>
          <DialogTitle>
            {selected ? selected.name : t('integration.attachTitle')}
          </DialogTitle>
          <DialogDescription>
            {selected ? t('integration.fillHint') : t('integration.pickHint')}
          </DialogDescription>
        </ModalHeader>

        {selected ? (
          <div className="space-y-4">
            <Button
              type="button"
              variant="ghost"
              size="sm"
              onClick={() => {
                setSelected(null)
              }}
            >
              <ArrowLeftGlassIcon size="1.4em" />
              {t('integration.back')}
            </Button>

            {selected.env_vars.map((field) => (
              <Field key={field.name}>
                <FieldLabel htmlFor={`integration-field-${field.name}`}>
                  {field.name}
                  {field.required ? null : t('integration.optional')}
                </FieldLabel>
                <Input
                  id={`integration-field-${field.name}`}
                  type={
                    field.type === 'api_key' || field.type === 'token'
                      ? 'password'
                      : 'text'
                  }
                  placeholder={field.placeholder ?? field.default ?? ''}
                  value={fieldValues[field.name] ?? ''}
                  onChange={(e) => {
                    const value = e.target.value
                    setFieldValues((prev) => ({ ...prev, [field.name]: value }))
                  }}
                />
                {field.default ? (
                  <FieldDescription>
                    {t('integration.defaultsTo', { value: field.default })}
                  </FieldDescription>
                ) : null}
              </Field>
            ))}

            <a
              href={selected.docs_url}
              target="_blank"
              rel="noreferrer noopener"
              className="inline-block text-xs text-primary underline underline-offset-4"
            >
              {t('integration.docs', { name: selected.name })}
            </a>

            {fieldErrors.length > 0 ? (
              <Alert variant="destructive">
                <AlertDescription>{fieldErrors.join(', ')}</AlertDescription>
              </Alert>
            ) : null}
            {attach.isError ? (
              <Alert variant="destructive">
                <AlertDescription>{attach.error.message}</AlertDescription>
              </Alert>
            ) : null}

            <ModalFooter>
              <Button
                type="button"
                disabled={attach.isPending}
                onClick={handleSubmit}
              >
                {attach.isPending
                  ? t('integration.attaching')
                  : t('integration.submit')}
              </Button>
            </ModalFooter>
          </div>
        ) : (
          <div className="space-y-4">
            <div className="relative">
              <SearchGlassIcon
                className="pointer-events-none absolute top-1/2 left-2.5 size-5 -translate-y-1/2 text-muted-foreground"
                aria-hidden="true"
              />
              <Input
                value={search}
                onChange={(e) => {
                  setSearch(e.target.value)
                }}
                placeholder={t('integration.searchPlaceholder')}
                aria-label={t('integration.search')}
                className="pl-8"
              />
            </div>
            {catalogQuery.isLoading ? (
              <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
                {Array.from({ length: 4 }).map((_, index) => (
                  <Skeleton key={index} className="h-20 w-full" />
                ))}
              </div>
            ) : catalogQuery.isError ? (
              <Alert variant="destructive">
                <AlertDescription>
                  {catalogQuery.error.message}
                </AlertDescription>
              </Alert>
            ) : (
              <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
                {filtered.map((entry) => (
                  <button
                    key={entry.key}
                    type="button"
                    onClick={() => {
                      handleSelect(entry)
                    }}
                    className="flex flex-col items-start gap-1 rounded-lg border border-border bg-card p-3 text-left transition-colors hover:bg-muted focus-visible:outline-none focus-visible:ring-3 focus-visible:ring-ring/50"
                  >
                    <span className="flex items-center gap-2 text-sm font-medium text-foreground">
                      <BrandLogoBadge
                        logoId={logoIdForIntegration(entry.key)}
                        className="size-6"
                      />
                      {entry.name}
                    </span>
                    <span className="text-xs text-muted-foreground">
                      {entry.description}
                    </span>
                  </button>
                ))}
              </div>
            )}
            {filtered.length === 0 && !catalogQuery.isLoading ? (
              <p className="py-6 text-center text-sm text-muted-foreground">
                {catalog.length === 0
                  ? t('integration.allAttached')
                  : t('integration.noMatch', { search })}
              </p>
            ) : null}
          </div>
        )}
      </div>
    </ModalShell>
  )
}
