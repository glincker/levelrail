import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Field, FieldError, FieldLabel } from '@/components/ui/field'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import {
  useNetworkSharesOptional,
  useTestNetworkShare,
} from '../queries/networkShares'

// Picks the registered share a destination lives on, with a reachability check.
export function NasShareField({
  label,
  value,
  error,
  onChange,
}: Readonly<{
  label: string
  value: string
  error?: string
  onChange: (id: string) => void
}>) {
  const { t } = useTranslation('backups')
  const { data: shares = [], isSuccess } = useNetworkSharesOptional()
  const test = useTestNetworkShare()
  const selected = shares.find((s) => s.id === value)
  return (
    <Field>
      <FieldLabel htmlFor="backup-target-share">{label}</FieldLabel>
      <Select
        value={value}
        onValueChange={(next) => {
          test.reset()
          onChange(next ?? '')
        }}
      >
        <SelectTrigger id="backup-target-share" className="w-full">
          <SelectValue>
            {selected?.name ?? t('nasTarget.chooseShare')}
          </SelectValue>
        </SelectTrigger>
        <SelectContent>
          {shares.map((share) => (
            <SelectItem key={share.id} value={share.id}>
              {share.name} ({share.protocol === 'cifs' ? 'SMB' : 'NFS'}{' '}
              {share.host})
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
      <FieldError>{error}</FieldError>
      {isSuccess && shares.length === 0 ? (
        <p className="text-sm text-muted-foreground">
          {t('nasTarget.noShares')}
        </p>
      ) : null}
      <div className="flex items-center gap-3">
        <Link to="/settings/network-shares" className="text-sm underline">
          {t('nasTarget.addShare')}
        </Link>
        {selected ? (
          <Button
            type="button"
            size="sm"
            variant="outline"
            disabled={test.isPending}
            onClick={() => {
              test.mutate(selected.id)
            }}
          >
            {t('nasTarget.testShare')}
          </Button>
        ) : null}
      </div>
      {test.isSuccess ? (
        <p role="status" className="text-sm text-muted-foreground">
          {t(
            test.data.mounted ? 'nasTarget.shareMounted' : 'nasTarget.shareOk',
          )}
        </p>
      ) : null}
      {test.isError ? <FieldError>{test.error.message}</FieldError> : null}
      {selected?.protocol === 'cifs' ? (
        <p className="text-sm text-tone-warning">{t('nasTarget.smbWarning')}</p>
      ) : null}
    </Field>
  )
}

// ref: bcd14c08e66f
