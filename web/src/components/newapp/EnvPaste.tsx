import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ClipboardGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Textarea } from '@/components/ui/textarea'
import { parseEnvBlock } from '../../lib/envParse'

/** Takes a whole dotenv block at once; values never leave the form state. */
export default function EnvPaste({
  onAdd,
}: {
  onAdd: (entries: { key: string; value: string }[]) => void
}) {
  const { t } = useTranslation('newApp')
  const [open, setOpen] = useState(false)
  const [text, setText] = useState('')
  const entries = parseEnvBlock(text)

  if (!open) {
    return (
      <Button
        type="button"
        size="sm"
        variant="outline"
        onClick={() => {
          setOpen(true)
        }}
      >
        <ClipboardGlassIcon aria-hidden="true" className="size-5" />
        {t('envPaste.open')}
      </Button>
    )
  }
  return (
    <div className="w-full space-y-2">
      <Textarea
        aria-label={t('envPaste.label')}
        placeholder={'KEY=value\nOTHER_KEY=value'}
        value={text}
        rows={4}
        autoFocus
        autoComplete="off"
        spellCheck={false}
        className="font-mono text-xs"
        onChange={(e) => {
          setText(e.target.value)
        }}
      />
      <div className="flex flex-wrap items-center gap-2">
        <Button
          type="button"
          size="sm"
          disabled={entries.length === 0}
          onClick={() => {
            onAdd(entries)
            setText('')
            setOpen(false)
          }}
        >
          {t('envPaste.add', { count: entries.length })}
        </Button>
        <Button
          type="button"
          size="sm"
          variant="ghost"
          onClick={() => {
            setText('')
            setOpen(false)
          }}
        >
          {t('envPaste.cancel')}
        </Button>
      </div>
    </div>
  )
}

// ref: be8160e50e7a
