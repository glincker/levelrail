import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { NativeSelect } from '@/components/ui/native-select'
import { useAppListOptional } from '../../queries/apps'
import {
  useActionItemIssues,
  useOpenActionItemIssue,
} from '../../queries/issues'
import { RepoIssueButton } from '../errorTracking/RepoIssueButton'

/** ActionItemIssues opens a repository issue per action item on the picked app. */
export function ActionItemIssues({
  incidentId,
  items,
}: {
  incidentId: string
  items: string[]
}) {
  const { t } = useTranslation('errors')
  const [app, setApp] = useState('')
  const apps = useAppListOptional()
  const links = useActionItemIssues(incidentId, app)
  const open = useOpenActionItemIssue(incidentId, app)

  return (
    <div className="space-y-2">
      <NativeSelect
        aria-label={t('repoIssue.pickApp')}
        value={app}
        onChange={(e) => {
          setApp(e.target.value)
        }}
      >
        <option value="">{t('repoIssue.pickApp')}</option>
        {(apps.data ?? []).map((a) => (
          <option key={a.name} value={a.name}>
            {a.name}
          </option>
        ))}
      </NativeSelect>
      <ul className="list-disc space-y-1 pl-4 text-sm">
        {items.map((item, index) => (
          <li key={item} className="break-words">
            <span className="mr-2">{item}</span>
            {app ? (
              <RepoIssueButton
                issue={links.data?.issues?.find((i) => i.index === index)}
                pending={open.isPending}
                onOpen={(confirmPublic) =>
                  open.mutateAsync({ index, confirmPublic })
                }
              />
            ) : null}
          </li>
        ))}
      </ul>
    </div>
  )
}

// ref: ba9536461fb1
