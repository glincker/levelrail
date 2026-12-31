import { useTranslation } from 'react-i18next'
import { LockGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Combobox } from '@/components/ui/combobox'
import type { NormalizedRepoOption } from '../lib/gitRepoOptions'
import { TruncatedText } from '@/components/ui/TruncatedText'

export function GitSelectedRepoBar({
  option,
  branch,
  branchOptions,
  branchesLoading,
  branchError,
  disabled,
  idPrefix,
  onBranchChange,
  onChange,
}: Readonly<{
  option: NormalizedRepoOption
  branch: string
  branchOptions: { value: string; label: string }[]
  branchesLoading: boolean
  branchError?: string
  disabled?: boolean
  idPrefix: string
  onBranchChange: (branch: string) => void
  onChange: () => void
}>) {
  const { t } = useTranslation('deploys')
  return (
    <div className="space-y-2">
      <div className="flex flex-wrap items-center gap-3 rounded-lg border border-state-selected-border bg-state-selected p-3">
        <div className="flex min-w-0 flex-1 items-center gap-1.5 text-sm font-medium text-foreground">
          <TruncatedText
            as="span"
            text={option.displayPath}
            className="truncate"
          />
          {option.private ? (
            <LockGlassIcon
              className="size-5 shrink-0 text-muted-foreground"
              aria-label={t('repoBar.private')}
            />
          ) : null}
        </div>
        <div className="w-full sm:w-56">
          <Combobox
            id={`${idPrefix}-branch`}
            options={branchOptions}
            value={branch}
            isLoading={branchesLoading}
            disabled={disabled}
            placeholder={t('repoBar.select')}
            searchPlaceholder={t('repoBar.search')}
            triggerClassName="font-mono"
            onValueChange={onBranchChange}
          />
        </div>
        <Button
          type="button"
          variant="ghost"
          size="sm"
          disabled={disabled}
          onClick={onChange}
        >
          {t('repoBar.change')}
        </Button>
      </div>
      {branchError ? (
        <p className="text-sm text-destructive">{branchError}</p>
      ) : null}
    </div>
  )
}
