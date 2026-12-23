import {
  useId,
  useState,
  type ChangeEvent,
  type ComponentType,
  type DragEvent,
  type ReactNode,
} from 'react'
import { useTranslation } from 'react-i18next'
import {
  CircleAlertGlassIcon,
  CircleCheckGlassIcon,
  FileTextGlassIcon,
  UploadGlassIcon,
  XGlassIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Label } from '@/components/ui/label'
import { Textarea } from '@/components/ui/textarea'
import { cn } from '@/lib/utils'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { ClipReveal } from '@/components/ui/ClipReveal'

export function FileTile({
  icon: Icon,
  optional = false,
  label,
  fileName,
  filled,
  errors,
  onRemove,
}: {
  icon: ComponentType<{ size?: string; className?: string }>
  optional?: boolean
  label: string
  fileName?: string
  filled: boolean
  errors: readonly string[]
  onRemove: () => void
}) {
  const { t } = useTranslation('ownCerts')
  return (
    <li
      className={cn(
        'flex min-w-0 flex-wrap items-center gap-2 rounded-md border px-2.5 py-2',
        errors.length > 0
          ? 'border-tone-danger-border bg-tone-danger-soft'
          : filled
            ? 'border-tone-success-border bg-tone-success-soft'
            : 'border-border bg-card',
      )}
    >
      <Icon
        size="1.2em"
        aria-hidden="true"
        className={filled ? 'text-tone-success' : 'text-muted-foreground'}
      />
      <span className="flex min-w-0 flex-1 flex-col leading-tight">
        <TruncatedText
          as="span"
          text={label}
          className="truncate text-xs font-medium text-foreground"
        />
        <span
          className={cn(
            'flex items-center gap-1 truncate text-[0.6875rem]',
            filled
              ? 'text-tone-success'
              : optional
                ? 'text-muted-foreground'
                : 'text-tone-warning',
          )}
        >
          {filled ? (
            <CircleCheckGlassIcon size="1em" aria-hidden="true" />
          ) : optional ? null : (
            <CircleAlertGlassIcon size="1em" aria-hidden="true" />
          )}
          <span className="truncate">
            <ClipReveal text={fileName} />
            {filled
              ? (fileName ?? t('upload.tile.pasted'))
              : optional
                ? t('upload.tile.optional')
                : t('upload.tile.missing')}
          </span>
        </span>
      </span>
      {filled ? (
        <Button
          type="button"
          variant="ghost"
          size="icon-xs"
          aria-label={t('upload.tile.remove', { what: label })}
          onClick={onRemove}
        >
          <XGlassIcon size="1em" aria-hidden="true" />
        </Button>
      ) : null}
      {errors.length > 0 ? (
        <ul role="alert" className="basis-full space-y-0.5">
          {errors.map((m) => (
            <li key={m} className="text-[0.6875rem] text-tone-danger">
              {m}
            </li>
          ))}
        </ul>
      ) : null}
    </li>
  )
}

export function DropZone({
  onFiles,
  title,
  hint,
  browseLabel,
  multiple = true,
}: {
  onFiles: (files: File[]) => void
  title: string
  hint: string
  browseLabel: string
  multiple?: boolean
}) {
  const inputId = useId()
  const [over, setOver] = useState(false)
  const drop = (e: DragEvent<HTMLLabelElement>) => {
    e.preventDefault()
    setOver(false)
    onFiles(Array.from(e.dataTransfer.files))
  }
  return (
    <label
      htmlFor={inputId}
      onDragOver={(e) => {
        e.preventDefault()
        setOver(true)
      }}
      onDragLeave={() => {
        setOver(false)
      }}
      onDrop={drop}
      className={cn(
        'flex cursor-pointer flex-col items-center gap-1.5 rounded-lg border-2 border-dashed px-4 py-6 text-center transition-colors focus-within:ring-2 focus-within:ring-ring motion-reduce:transition-none',
        over
          ? 'border-state-accent bg-state-selected'
          : 'border-border hover:border-muted-foreground/50 hover:bg-muted/40',
      )}
    >
      <span className="inline-flex size-10 items-center justify-center rounded-full bg-muted text-muted-foreground">
        <UploadGlassIcon size="1.3em" aria-hidden="true" />
      </span>
      <span className="text-sm font-medium text-foreground">{title}</span>
      <span className="text-xs text-muted-foreground">{hint}</span>
      <input
        id={inputId}
        type="file"
        multiple={multiple}
        accept=".pem,.crt,.cer,.key,.der,.pfx,.p12"
        aria-label={browseLabel}
        className="sr-only"
        onChange={(e: ChangeEvent<HTMLInputElement>) => {
          onFiles(Array.from(e.target.files ?? []))
          e.target.value = ''
        }}
      />
    </label>
  )
}

export function PasteField({
  id,
  label,
  value,
  onChange,
}: {
  id: string
  label: string
  value: string
  onChange: (next: string) => void
}) {
  return (
    <div className="space-y-1">
      <Label htmlFor={id}>{label}</Label>
      <Textarea
        id={id}
        value={value}
        rows={3}
        spellCheck={false}
        autoComplete="off"
        className="max-h-32 font-mono text-xs"
        placeholder="-----BEGIN"
        onChange={(e) => {
          onChange(e.target.value)
        }}
      />
    </div>
  )
}

/** Drop zone and tiles first, raw PEM text behind a toggle. */
export function PasteToggle({ children }: { children: ReactNode }) {
  const { t } = useTranslation('ownCerts')
  const [open, setOpen] = useState(false)
  const id = useId()
  return (
    <>
      <Button
        type="button"
        variant="ghost"
        size="sm"
        aria-expanded={open}
        aria-controls={id}
        onClick={() => {
          setOpen((v) => !v)
        }}
      >
        <FileTextGlassIcon size="1.1em" aria-hidden="true" />
        {open ? t('upload.pasteHide') : t('upload.pasteShow')}
      </Button>
      <div id={id} hidden={!open} className="space-y-3">
        {children}
      </div>
    </>
  )
}

// ref: 06b2da4de1fc
