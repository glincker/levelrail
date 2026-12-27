import { useTranslation } from 'react-i18next'
import {
  Field,
  FieldDescription,
  FieldError,
  FieldLabel,
} from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { useGitSourceCommits } from '../queries/gitSourceCommits'
import { branchNameProblem } from '../lib/formChecks'

// Changes only the branch of a connected source. Suggestions come from the
// stored connection, so they work for private repos; typing still works
// when the list cannot be read.
export function GitSourceBranchField({
  appName,
  repoUrl,
  value,
  disabled,
  onChange,
}: Readonly<{
  appName: string
  repoUrl: string
  value: string
  disabled?: boolean
  onChange: (branch: string) => void
}>) {
  const { t } = useTranslation(['gitBuild', 'formChecks'])
  const query = useGitSourceCommits(appName, '', true)
  // The list belongs to the saved repository, not to a newly picked one.
  const branches =
    query.data?.repo_url === repoUrl ? (query.data.branches ?? []) : []

  const problem = branchNameProblem(value)

  return (
    <Field data-invalid={problem ? true : undefined}>
      <FieldLabel htmlFor="git-source-branch">
        {t('branchPicker.label')}
      </FieldLabel>
      <Input
        id="git-source-branch"
        list="git-source-branch-options"
        className="font-mono"
        autoComplete="off"
        spellCheck={false}
        value={value}
        disabled={disabled}
        aria-invalid={problem ? true : undefined}
        onChange={(e) => {
          onChange(e.target.value)
        }}
      />
      <datalist id="git-source-branch-options">
        {branches.map((b) => (
          <option key={b} value={b} />
        ))}
      </datalist>
      {problem ? <FieldError>{t(`formChecks:${problem}`)}</FieldError> : null}
      <FieldDescription>
        {branches.length > 0
          ? t('branchPicker.listed', { total: branches.length })
          : t('branchPicker.typed')}
      </FieldDescription>
    </Field>
  )
}

// ref: 7dbfe452836c
