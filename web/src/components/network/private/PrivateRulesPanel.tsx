import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { toast } from '@/components/ui/toast'
import { useIsRoot } from '../../../hooks/useIsRoot'
import {
  useCreatePrivateNetworkRule,
  useDeletePrivateNetworkRule,
  type PrivateNetworkRule,
} from '../../../queries/privateNetworks'
import { MemberDnsNames } from './PrivateNetworksPanel'
import { TruncatedText } from '@/components/ui/TruncatedText'

function AppSelect({
  label,
  apps,
  value,
  onChange,
}: {
  label: string
  apps: string[]
  value: string
  onChange: (v: string) => void
}) {
  const { t } = useTranslation('privateNetworks')
  return (
    <div className="space-y-1.5">
      <Label>{label}</Label>
      <Select value={value} onValueChange={(v) => onChange(v ?? '')}>
        <SelectTrigger className="w-48" aria-label={label}>
          <SelectValue placeholder={t('rules.pickApp')} />
        </SelectTrigger>
        <SelectContent>
          {apps.map((a) => (
            <SelectItem key={a} value={a}>
              {a}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
    </div>
  )
}

export function PrivateRulesPanel({
  rules,
  apps,
  remoteApps = [],
}: {
  rules: PrivateNetworkRule[]
  apps: string[]
  remoteApps?: string[]
}) {
  const { t } = useTranslation('privateNetworks')
  const isRoot = useIsRoot()
  const create = useCreatePrivateNetworkRule()
  const remove = useDeletePrivateNetworkRule()
  const [from, setFrom] = useState('')
  const [to, setTo] = useState('')
  const [note, setNote] = useState('')
  const [removing, setRemoving] = useState<PrivateNetworkRule | null>(null)
  const onError = (err: Error) =>
    toast.add({ title: err.message, type: 'error' })

  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('rules.title')}</CardTitle>
        <CardDescription>{t('rules.description')}</CardDescription>
      </CardHeader>
      <CardContent className="space-y-4">
        {isRoot ? (
          <form
            className="flex flex-wrap items-end gap-3"
            onSubmit={(e) => {
              e.preventDefault()
              create.mutate(
                { from, to, note },
                {
                  onSuccess: () => {
                    setFrom('')
                    setTo('')
                    setNote('')
                  },
                  onError,
                },
              )
            }}
          >
            <AppSelect
              label={t('rules.from')}
              apps={apps}
              value={from}
              onChange={setFrom}
            />
            <AppSelect
              label={t('rules.to')}
              apps={apps}
              value={to}
              onChange={setTo}
            />
            <div className="space-y-1.5">
              <Label htmlFor="pn-rule-note">{t('rules.note')}</Label>
              <Input
                id="pn-rule-note"
                value={note}
                onChange={(e) => setNote(e.target.value)}
                placeholder={t('rules.notePlaceholder')}
                className="w-56"
              />
            </div>
            <Button
              type="submit"
              disabled={create.isPending || !from || !to || from === to}
            >
              {t('rules.add')}
            </Button>
          </form>
        ) : null}
        {rules.length === 0 ? (
          <p className="text-sm text-muted-foreground">{t('rules.empty')}</p>
        ) : (
          <ul className="divide-y divide-border rounded-lg border border-border">
            {rules.map((r) => (
              <li
                key={r.id}
                className="flex items-center justify-between gap-3 px-3 py-2"
              >
                <div className="min-w-0 space-y-1">
                  <p className="truncate text-sm font-medium">
                    {r.from} / {r.to}
                  </p>
                  {r.note ? (
                    <TruncatedText
                      as="p"
                      text={r.note}
                      className="truncate text-xs text-muted-foreground"
                    />
                  ) : null}
                  <MemberDnsNames
                    members={[r.from, r.to]}
                    names={r.member_names}
                    remoteApps={remoteApps}
                  />
                </div>
                {isRoot ? (
                  <Button
                    size="sm"
                    variant="outline"
                    disabled={remove.isPending}
                    onClick={() => setRemoving(r)}
                  >
                    {t('rules.remove')}
                  </Button>
                ) : null}
              </li>
            ))}
          </ul>
        )}
        <ConfirmDialog
          open={removing !== null}
          onOpenChange={(open) => {
            if (!open) setRemoving(null)
          }}
          tone="destructive"
          title={t('rules.confirmTitle', {
            from: removing?.from ?? '',
            to: removing?.to ?? '',
          })}
          description={t('rules.confirmBody', {
            from: removing?.from ?? '',
            to: removing?.to ?? '',
          })}
          confirmLabel={t('rules.remove')}
          onConfirm={() => {
            if (removing) {
              remove.mutate(removing.id, {
                onSuccess: () =>
                  toast.add({ title: t('rules.removed'), type: 'success' }),
                onError,
              })
            }
            setRemoving(null)
          }}
        />
      </CardContent>
    </Card>
  )
}
