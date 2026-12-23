import { useId, useMemo, useState, type FormEvent } from 'react'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { SearchGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Field, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Skeleton } from '@/components/ui/skeleton'
import { TemplateLogoTile } from '../TemplateLogoTile'
import {
  useServiceTemplates,
  type ServiceTemplateListItem,
} from '../../queries/serviceTemplates'
import type { NameError } from '../../lib/canvasDraft'
import { ClipReveal } from '@/components/ui/ClipReveal'

export interface TemplatePickerHandlers {
  suggest: (base: string) => string
  validate: (name: string) => NameError | null
  onAdd: (templateId: string, name: string) => void
}

const matches = (t: ServiceTemplateListItem, q: string) =>
  !q ||
  t.name.toLowerCase().includes(q) ||
  t.slogan.toLowerCase().includes(q) ||
  t.category.toLowerCase().includes(q)

// Lists the same catalog as /templates and adds the pick to the draft as a
// named app; nothing installs until the draft is applied.
export default function TemplatePicker({
  open,
  onOpenChange,
  suggest,
  validate,
  onAdd,
}: TemplatePickerHandlers & {
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  const t = useUntypedNamespaceT('canvas')
  const uid = useId()
  const query = useServiceTemplates()
  const [search, setSearch] = useState('')
  const [picked, setPicked] = useState<ServiceTemplateListItem | null>(null)
  const [name, setName] = useState('')
  const [submitted, setSubmitted] = useState(false)

  const q = search.trim().toLowerCase()
  const shown = useMemo(
    () => (query.data ?? []).filter((x) => matches(x, q)),
    [query.data, q],
  )
  const nameErr = validate(name)

  function pick(tpl: ServiceTemplateListItem) {
    setPicked(tpl)
    setName(suggest(tpl.id))
    setSubmitted(false)
  }

  function submit(e: FormEvent) {
    e.preventDefault()
    setSubmitted(true)
    if (!picked || nameErr) return
    onAdd(picked.id, name.trim())
    setPicked(null)
    setSearch('')
    setSubmitted(false)
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-xl">
        <form onSubmit={submit} noValidate className="space-y-3">
          <DialogHeader>
            <DialogTitle>{t('templatePicker.title')}</DialogTitle>
            <DialogDescription>
              {t('templatePicker.description')}
            </DialogDescription>
          </DialogHeader>
          <div className="relative">
            <SearchGlassIcon
              className="pointer-events-none absolute top-1/2 left-2.5 size-5 -translate-y-1/2 text-muted-foreground"
              aria-hidden="true"
            />
            <Input
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              placeholder={t('templatePicker.search')}
              aria-label={t('templatePicker.search')}
              className="pl-8"
            />
          </div>
          {query.isLoading ? (
            <Skeleton className="h-40 w-full" />
          ) : query.isError ? (
            <p role="alert" className="text-sm text-destructive">
              {t('templatePicker.loadError')}
            </p>
          ) : (
            <ul
              aria-label={t('templatePicker.list')}
              className="max-h-64 space-y-1 overflow-y-auto"
            >
              {shown.map((tpl) => (
                <li key={tpl.id}>
                  <button
                    type="button"
                    aria-pressed={picked?.id === tpl.id}
                    onClick={() => pick(tpl)}
                    className="flex w-full items-center gap-2 rounded-md border border-transparent p-2 text-left hover:bg-muted focus-visible:outline-none focus-visible:ring-3 focus-visible:ring-ring/50 aria-pressed:border-state-accent aria-pressed:bg-state-selected"
                  >
                    <TemplateLogoTile id={tpl.id} name={tpl.name} />
                    <span className="min-w-0 flex-1">
                      <span className="block truncate text-sm font-medium">
                        <ClipReveal text={tpl.name} />
                        {tpl.name}
                      </span>
                      <span className="block truncate text-xs text-muted-foreground">
                        <ClipReveal text={tpl.slogan} />
                        {tpl.slogan}
                      </span>
                    </span>
                  </button>
                </li>
              ))}
              {shown.length === 0 ? (
                <li className="py-4 text-center text-sm text-muted-foreground">
                  {t('templatePicker.empty')}
                </li>
              ) : null}
            </ul>
          )}
          <DialogFooter className="items-end sm:flex-row">
            <Field className="flex-1">
              <FieldLabel htmlFor={`${uid}-name`}>
                {t('templatePicker.name')}
              </FieldLabel>
              <Input
                id={`${uid}-name`}
                value={name}
                disabled={!picked}
                autoComplete="off"
                aria-invalid={submitted && nameErr !== null}
                aria-describedby={`${uid}-err`}
                onChange={(e) => setName(e.target.value)}
              />
              {submitted && nameErr ? (
                <p
                  id={`${uid}-err`}
                  role="alert"
                  className="text-xs text-destructive"
                >
                  {t(`errors.${nameErr}`)}
                </p>
              ) : null}
            </Field>
            <Button type="submit" disabled={!picked}>
              {t('templatePicker.submit')}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}

// ref: b68c89d61511
