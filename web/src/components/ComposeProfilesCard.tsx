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
import { Checkbox } from '@/components/ui/checkbox'
import { Label } from '@/components/ui/label'
import { toast } from '@/components/ui/toast'
import { useComposeProfiles, useSetComposeProfiles } from '../queries/gitRemote'
import type { ComposeProfiles } from '../types/gitRemote'

function ProfilesForm({
  appName,
  data,
}: {
  appName: string
  data: ComposeProfiles
}) {
  const { t } = useTranslation('gitBuild')
  const save = useSetComposeProfiles(appName)
  const [picked, setPicked] = useState(data.selected)
  const names = [...new Set([...data.available, ...data.selected])].sort()
  const dirty =
    picked.length !== data.selected.length ||
    picked.some((p) => !data.selected.includes(p))
  const removes = data.selected.some((p) => !picked.includes(p))

  return (
    <form
      className="space-y-3"
      onSubmit={(e) => {
        e.preventDefault()
        save.mutate(picked, {
          onSuccess: () => {
            toast.add({ title: t('composeProfiles.saved'), type: 'success' })
          },
        })
      }}
    >
      <ul className="flex flex-wrap gap-x-6 gap-y-3">
        {names.map((name) => (
          <li key={name} className="flex items-center gap-2">
            <Checkbox
              id={`compose-profile-${name}`}
              checked={picked.includes(name)}
              onCheckedChange={(on) => {
                setPicked((cur) =>
                  on ? [...cur, name] : cur.filter((p) => p !== name),
                )
              }}
            />
            <Label htmlFor={`compose-profile-${name}`}>{name}</Label>
            {data.available.includes(name) ? null : (
              <span className="text-xs text-muted-foreground">
                {t('composeProfiles.notInFile')}
              </span>
            )}
          </li>
        ))}
      </ul>
      {removes ? (
        <p className="text-sm text-muted-foreground" role="status">
          {t('composeProfiles.removes')}
        </p>
      ) : null}
      <Button type="submit" size="sm" disabled={!dirty || save.isPending}>
        {save.isPending ? t('saving') : t('composeProfiles.save')}
      </Button>
      {save.isError ? (
        <p className="text-sm text-destructive" role="alert">
          {save.error.message}
        </p>
      ) : null}
    </form>
  )
}

// Which compose profiles a deploy from git starts. A stack with none renders nothing.
export function ComposeProfilesCard({ appName }: { appName: string }) {
  const { t } = useTranslation('gitBuild')
  const query = useComposeProfiles(appName)
  const data = query.data
  if (
    !query.isError &&
    (!data || data.available.length + data.selected.length === 0)
  ) {
    return null
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('composeProfiles.title')}</CardTitle>
        <CardDescription>{t('composeProfiles.description')}</CardDescription>
      </CardHeader>
      <CardContent>
        {data ? (
          <ProfilesForm
            key={data.selected.join(',')}
            appName={appName}
            data={data}
          />
        ) : (
          <p className="text-sm text-destructive" role="alert">
            {query.error?.message}
          </p>
        )}
      </CardContent>
    </Card>
  )
}

// ref: b7fc86fed88d
