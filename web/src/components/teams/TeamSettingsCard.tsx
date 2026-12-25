import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Input } from '@/components/ui/input'
import { toast } from '@/components/ui/toast'
import {
  useDeleteTeam,
  useRenameTeam,
  type TeamResource,
} from '../../queries/teams'

// Keyed by team id in the parent so the name field resets on switch.
export function TeamSettingsCard({
  team,
  canDelete,
}: {
  team: TeamResource
  canDelete: boolean
}) {
  const { t } = useTranslation('teams')
  const rename = useRenameTeam(team.id)
  const remove = useDeleteTeam(team.id)
  const [name, setName] = useState(team.name)
  const [confirming, setConfirming] = useState(false)
  const next = name.trim()

  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('manage.title')}</CardTitle>
      </CardHeader>
      <CardContent className="flex flex-wrap items-center justify-between gap-3">
        <form
          className="flex min-w-64 flex-1 gap-2"
          onSubmit={(e) => {
            e.preventDefault()
            rename.mutate(next, {
              onSuccess: () =>
                toast.add({ title: t('manage.renamed'), type: 'success' }),
              onError: (err) =>
                toast.add({
                  title: t('errors.generic', { message: err.message }),
                  type: 'error',
                }),
            })
          }}
        >
          <Input
            aria-label={t('page.createName')}
            value={name}
            onChange={(e) => {
              setName(e.target.value)
            }}
          />
          <Button
            type="submit"
            variant="outline"
            disabled={next === '' || next === team.name || rename.isPending}
          >
            {t('manage.rename')}
          </Button>
        </form>
        {canDelete ? (
          <Button
            type="button"
            variant="destructive"
            onClick={() => {
              remove.reset()
              setConfirming(true)
            }}
          >
            {t('manage.delete')}
          </Button>
        ) : null}
      </CardContent>
      <ConfirmDialog
        open={confirming}
        onOpenChange={setConfirming}
        tone="destructive"
        title={t('manage.deleteTitle', { name: team.name })}
        description={t('manage.deleteBody')}
        confirmLabel={t('manage.delete')}
        requireTyped={team.name}
        pending={remove.isPending}
        error={remove.error?.message ?? null}
        onConfirm={() => {
          remove.mutate(undefined, {
            onSuccess: () => {
              setConfirming(false)
              toast.add({ title: t('manage.deleted'), type: 'success' })
            },
          })
        }}
      />
    </Card>
  )
}

// ref: 748200f0363c
