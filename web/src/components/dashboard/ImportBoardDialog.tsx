import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { UploadGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { Textarea } from '@/components/ui/textarea'
import { Input } from '@/components/ui/input'
import {
  previewDashboardImport,
  previewDashboardUrl,
} from '@/queries/customDashboards'
import { useTextFilePick } from '../../hooks/useTextFilePick'
import type { DashboardDoc } from '@/types/dashboards'

const PREVIEW_DEBOUNCE_MS = 300

type Preview =
  | { state: 'idle' }
  | { state: 'ok'; doc: DashboardDoc }
  | { state: 'error'; message: string }

/** Paste or pick a YAML or JSON board; the server validates it and the summary shows before anything is saved. */
export function ImportBoardDialog({
  busy,
  onOpenChange,
  onImport,
  onImportUrl,
}: {
  busy: boolean
  onOpenChange: (open: boolean) => void
  onImport: (text: string) => void
  onImportUrl?: (url: string) => void
}) {
  const { t } = useTranslation('dashboard')
  const [text, setText] = useState('')
  const [preview, setPreview] = useState<Preview>({ state: 'idle' })
  const [address, setAddress] = useState('')
  const [fetched, setFetched] = useState<Preview>({ state: 'idle' })
  const [fetching, setFetching] = useState(false)
  const picker = useTextFilePick()
  const fileRef = useRef<HTMLInputElement>(null)

  useEffect(() => {
    if (!text.trim()) return
    const ctl = new AbortController()
    const timer = setTimeout(() => {
      previewDashboardImport(text, ctl.signal).then(
        (doc) => {
          setPreview({ state: 'ok', doc })
        },
        (e: Error) => {
          if (ctl.signal.aborted) return
          setPreview({ state: 'error', message: e.message })
        },
      )
    }, PREVIEW_DEBOUNCE_MS)
    return () => {
      clearTimeout(timer)
      ctl.abort()
    }
  }, [text])

  const fromUrl = !text.trim() && fetched.state !== 'idle'
  const shown: Preview = text.trim()
    ? preview
    : fromUrl
      ? fetched
      : { state: 'idle' }

  const fetchAddress = () => {
    setFetching(true)
    previewDashboardUrl(address.trim()).then(
      (doc) => {
        setFetched({ state: 'ok', doc })
        setFetching(false)
      },
      (e: Error) => {
        setFetched({ state: 'error', message: e.message })
        setFetching(false)
      },
    )
  }
  return (
    <ModalShell
      open={true}
      onOpenChange={onOpenChange}
      size="sm"
      title={t('manage.import')}
      focusBody
    >
      <div className="grid gap-4">
        <Textarea
          value={text}
          rows={10}
          spellCheck={false}
          className="font-mono"
          placeholder={t('manage.importPaste')}
          aria-label={t('manage.importPaste')}
          onChange={(e) => {
            setText(e.target.value)
          }}
        />
        <div>
          <Button
            type="button"
            variant="outline"
            size="sm"
            onClick={() => {
              fileRef.current?.click()
            }}
          >
            <UploadGlassIcon size="1.4em" aria-hidden="true" />
            {t('manage.importChoose')}
          </Button>
          <input
            ref={fileRef}
            type="file"
            accept=".yaml,.yml,.json,application/json,application/yaml,text/yaml"
            className="sr-only"
            tabIndex={-1}
            aria-label={t('manage.importFile')}
            onChange={(e) => {
              const f = e.target.files?.[0]
              void picker.read(f).then((next) => {
                if (next !== null) setText(next)
              })
              e.target.value = ''
            }}
          />
        </div>
        {picker.error ? (
          <p role="alert" className="text-sm text-destructive">
            {picker.error}
          </p>
        ) : null}
        {onImportUrl ? (
          <div className="flex items-center gap-2">
            <Input
              type="url"
              value={address}
              placeholder={t('manage.importUrlPlaceholder')}
              aria-label={t('manage.importUrl')}
              onChange={(e) => {
                setAddress(e.target.value)
                setFetched({ state: 'idle' })
              }}
            />
            <Button
              type="button"
              variant="outline"
              size="sm"
              disabled={fetching || !address.trim().startsWith('https://')}
              onClick={fetchAddress}
            >
              {t('manage.importFetch')}
            </Button>
          </div>
        ) : null}
        <div aria-live="polite" className="min-h-10 text-sm">
          {shown.state === 'error' ? (
            <p className="text-destructive">{shown.message}</p>
          ) : null}
          {shown.state === 'ok' ? (
            <p>
              <span className="font-medium">{shown.doc.name}</span>
              {' · '}
              {t('manage.importWidgets', { count: shown.doc.widgets.length })}
              {shown.doc.requires?.length
                ? ` · ${t('manage.importRequires', { list: shown.doc.requires.join(', ') })}`
                : ''}
            </p>
          ) : null}
        </div>
        <ModalFooter>
          <Button
            type="button"
            variant="outline"
            onClick={() => {
              onOpenChange(false)
            }}
          >
            {t('manage.cancel')}
          </Button>
          <Button
            type="button"
            disabled={busy || shown.state !== 'ok'}
            onClick={() => {
              if (fromUrl && onImportUrl) onImportUrl(address.trim())
              else onImport(text)
            }}
          >
            {t('manage.importSubmit')}
          </Button>
        </ModalFooter>
      </div>
    </ModalShell>
  )
}
