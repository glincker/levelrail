import { useMemo, useRef, useState, type DragEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { ClipboardListGlassIcon, UploadGlassIcon } from '@thesvg/ui-react'
import {
  classifyEnvImport,
  parseEnvBlock,
  type EnvEntry,
  type EnvImportRow,
} from '../lib/envParse'
import { useTextFilePick } from '../hooks/useTextFilePick'
import { EnvTextWarnings } from './env/EnvTextWarnings'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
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
import { Textarea } from '@/components/ui/textarea'
import { cn } from '@/lib/utils'

type ConflictChoice = 'overwrite' | 'keep'

function ImportPreviewTable({
  rows,
  conflict,
}: {
  rows: EnvImportRow[]
  conflict: ConflictChoice
}) {
  const { t } = useTranslation('envDialogs')
  return (
    <div className="max-h-56 overflow-auto rounded-md border border-border">
      <table
        className="w-full text-left text-xs"
        aria-label={t('paste.preview')}
      >
        <thead className="sticky top-0 bg-muted text-muted-foreground">
          <tr>
            <th className="px-2 py-1 font-medium">{t('paste.key')}</th>
            <th className="px-2 py-1 font-medium">{t('paste.value')}</th>
            <th className="px-2 py-1 font-medium">{t('paste.result')}</th>
          </tr>
        </thead>
        <tbody>
          {rows.map((row) => (
            <tr key={row.key} className="border-t border-border">
              <td className="px-2 py-1 font-mono">{row.key}</td>
              <td className="max-w-[12rem] truncate px-2 py-1 font-mono text-muted-foreground">
                {row.status === 'changed' && row.previous !== undefined ? (
                  <>
                    <span className="line-through">{row.previous}</span>
                    {' → '}
                  </>
                ) : null}
                {row.value}
              </td>
              <td className="px-2 py-1">
                <Badge
                  variant={row.status === 'unchanged' ? 'muted' : 'outline'}
                >
                  {row.status === 'changed' && conflict === 'keep'
                    ? t('paste.status.kept')
                    : t(`paste.status.${row.status}`)}
                </Badge>
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}

// Paste-or-upload .env dialog. Parsed rows are previewed against the form's
// current values (new, changed, unchanged) and only staged into the form
// once the user clicks Import, so nothing is saved by this dialog itself.
export function EnvPasteDialog({
  placeholder,
  getCurrent,
  onApply,
}: {
  placeholder: string
  getCurrent: () => Record<string, string>
  onApply: (entries: EnvEntry[]) => void
}) {
  const { t } = useTranslation('envDialogs')
  const [open, setOpen] = useState(false)
  const [text, setText] = useState('')
  const [conflict, setConflict] = useState<ConflictChoice>('overwrite')
  const [isDragging, setIsDragging] = useState(false)
  const [fileError, setFileError] = useState<string | undefined>()
  const picker = useTextFilePick()
  const readError = picker.error ?? fileError
  const fileInputRef = useRef<HTMLInputElement>(null)

  const rows = useMemo(
    () => (open ? classifyEnvImport(getCurrent(), parseEnvBlock(text)) : []),
    // getCurrent reads live form state; re-evaluate when the text or dialog changes.
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [open, text],
  )
  const applicable = rows.filter(
    (r) =>
      r.status === 'new' ||
      (r.status === 'changed' && conflict === 'overwrite'),
  )
  const counts = {
    new: rows.filter((r) => r.status === 'new').length,
    changed: rows.filter((r) => r.status === 'changed').length,
    unchanged: rows.filter((r) => r.status === 'unchanged').length,
  }

  const reset = () => {
    setText('')
    setFileError(undefined)
    picker.setError(null)
    setIsDragging(false)
    setConflict('overwrite')
  }

  const importEnvFile = async (file: File) => {
    setFileError(undefined)
    const content = await picker.read(file)
    if (content === null) return
    if (parseEnvBlock(content).length === 0) {
      setFileError(t('paste.noPairs', { name: file.name }))
      return
    }
    setText(content)
  }

  const handleDrop = (e: DragEvent<HTMLDivElement>) => {
    e.preventDefault()
    setIsDragging(false)
    const file = e.dataTransfer.files?.[0]
    if (file) void importEnvFile(file)
  }

  return (
    <ModalShell
      open={open}
      onOpenChange={(next) => {
        setOpen(next)
        if (!next) reset()
      }}
      size="md"
      keepOpenOnOutsidePress={text !== ''}
      trigger={
        <DialogTrigger
          render={<Button type="button" variant="outline" size="sm" />}
        >
          <ClipboardListGlassIcon size="1.4em" />
          {t('paste.trigger')}
        </DialogTrigger>
      }
      focusBody
    >
      <div className="grid gap-4">
        <ModalHeader>
          <DialogTitle>{t('paste.trigger')}</DialogTitle>
          <DialogDescription>{t('paste.description')}</DialogDescription>
        </ModalHeader>
        <div
          data-testid="env-file-dropzone"
          className={cn(
            'flex flex-col items-center gap-2 rounded-md border border-dashed p-4 text-center transition-colors',
            isDragging ? 'border-state-accent bg-accent' : 'border-border',
          )}
          onDragOver={(e) => {
            e.preventDefault()
            setIsDragging(true)
          }}
          onDragLeave={() => {
            setIsDragging(false)
          }}
          onDrop={handleDrop}
        >
          <UploadGlassIcon className="size-6 text-muted-foreground" />
          <p className="text-sm text-muted-foreground">{t('paste.drop')}</p>
          <Button
            type="button"
            variant="outline"
            size="sm"
            onClick={() => {
              fileInputRef.current?.click()
            }}
          >
            {t('paste.browse')}
          </Button>
          <input
            ref={fileInputRef}
            type="file"
            accept=".env,text/plain"
            className="sr-only"
            aria-label={t('paste.upload')}
            onChange={(e) => {
              const file = e.target.files?.[0]
              if (file) void importEnvFile(file)
              e.target.value = ''
            }}
          />
        </div>
        {readError ? (
          <Alert variant="destructive">
            <AlertDescription>{readError}</AlertDescription>
          </Alert>
        ) : null}
        <Textarea
          value={text}
          onChange={(e) => {
            setText(e.target.value)
          }}
          className="min-h-32 font-mono"
          placeholder={placeholder}
          aria-label={t('paste.content')}
          autoFocus
        />
        <EnvTextWarnings text={text} />
        {rows.length > 0 ? (
          <div className="space-y-2">
            <p className="text-xs text-muted-foreground">
              {[
                t('paste.countNew', { count: counts.new }),
                t('paste.countChanged', { count: counts.changed }),
                t('paste.countUnchanged', { count: counts.unchanged }),
              ].join(', ')}
            </p>
            <ImportPreviewTable rows={rows} conflict={conflict} />
            {counts.changed > 0 ? (
              <fieldset className="flex flex-wrap items-center gap-4 text-sm">
                <legend className="sr-only">{t('paste.conflict')}</legend>
                {(
                  [
                    ['overwrite', 'paste.overwrite'],
                    ['keep', 'paste.keep'],
                  ] as const
                ).map(([value, label]) => (
                  <label key={value} className="flex items-center gap-1.5">
                    <input
                      type="radio"
                      name="env-import-conflict"
                      value={value}
                      checked={conflict === value}
                      onChange={() => {
                        setConflict(value)
                      }}
                    />
                    {t(label)}
                  </label>
                ))}
              </fieldset>
            ) : null}
          </div>
        ) : null}
        <ModalFooter>
          <Button
            type="button"
            variant="outline"
            onClick={() => {
              setOpen(false)
              reset()
            }}
          >
            {t('paste.cancel')}
          </Button>
          <Button
            type="button"
            disabled={applicable.length === 0}
            onClick={() => {
              onApply(applicable.map(({ key, value }) => ({ key, value })))
              setOpen(false)
              reset()
            }}
          >
            {t('paste.import')}
          </Button>
        </ModalFooter>
      </div>
    </ModalShell>
  )
}
