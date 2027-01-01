import { useTranslation } from 'react-i18next'
import { useTextFilePick } from '../hooks/useTextFilePick'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Textarea } from '@/components/ui/textarea'
import { useCloudAccounts } from '../queries/cloudAccounts'
import type { ImportSourceConfig } from '../lib/platformImportSources'

const TYPED_TOKEN = 'token'

interface AccountProps {
  value: string
  onChange: (v: string) => void
}

// Offers a connected DigitalOcean account so no token has to be pasted.
export function ImportCloudAccountField({ value, onChange }: AccountProps) {
  const { t } = useTranslation('migration')
  const { data } = useCloudAccounts()
  const accounts = (data ?? []).filter(
    (a) => a.provider === 'digitalocean' && a.status !== 'disabled',
  )
  if (accounts.length === 0) return null
  return (
    <div className="space-y-1.5">
      <Label htmlFor="import-account">{t('platformImport.account')}</Label>
      <Select
        value={value || TYPED_TOKEN}
        onValueChange={(v) => onChange(!v || v === TYPED_TOKEN ? '' : v)}
      >
        <SelectTrigger id="import-account">
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          <SelectItem value={TYPED_TOKEN}>
            {t('platformImport.accountToken')}
          </SelectItem>
          {accounts.map((a) => (
            <SelectItem key={a.id} value={a.id}>
              {a.label || a.id}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
    </div>
  )
}

interface PasteProps {
  source: ImportSourceConfig
  value: string
  onChange: (v: string) => void
}

export function ImportPasteField({ source, value, onChange }: PasteProps) {
  const { t } = useTranslation('migration')
  const picker = useTextFilePick()
  return (
    <div className="space-y-1.5">
      <Label htmlFor="import-snapshot">
        {t('platformImport.pasteLabel', { name: source.label })}
      </Label>
      <Textarea
        id="import-snapshot"
        required
        rows={8}
        autoComplete="off"
        spellCheck={false}
        className="font-mono text-xs"
        value={value}
        onChange={(e) => onChange(e.target.value)}
      />
      <Input
        type="file"
        aria-label={t('platformImport.pasteFile')}
        onChange={(e) => {
          void picker.read(e.target.files?.[0]).then((text) => {
            if (text !== null) onChange(text)
          })
        }}
      />
      {picker.error ? (
        <p role="alert" className="text-sm text-destructive">
          {picker.error}
        </p>
      ) : null}
    </div>
  )
}

// ref: 11fd600e7ca7
