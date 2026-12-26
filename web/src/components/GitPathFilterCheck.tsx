import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Label } from '@/components/ui/label'
import { Textarea } from '@/components/ui/textarea'
import { LevelrailLoader } from '@/components/ui/levelrail-loader'
import { useCheckGitSourceAffected } from '../queries/gitBuildSettings'

// Asks the server what a push of these files would do, so the answer uses the
// same matching as a real push. It judges the saved filters only.
export function GitPathFilterCheck({
  appName,
  dirty,
}: Readonly<{ appName: string; dirty: boolean }>) {
  const { t } = useTranslation('gitBuild')
  const [files, setFiles] = useState('')
  const check = useCheckGitSourceAffected(appName)
  const list = files
    .split('\n')
    .map((f) => f.trim())
    .filter(Boolean)
  const verdict = dirty ? undefined : check.data

  return (
    <div className="space-y-2 border-t pt-4">
      <Label htmlFor="path-check-files">{t('pathCheck.label')}</Label>
      <Textarea
        id="path-check-files"
        value={files}
        rows={3}
        spellCheck={false}
        className="font-mono text-xs"
        placeholder={'src/index.ts\ndocs/readme.md'}
        onChange={(e) => {
          setFiles(e.target.value)
          check.reset()
        }}
      />
      {dirty ? (
        <p className="text-xs text-muted-foreground">
          {t('pathCheck.unsaved')}
        </p>
      ) : null}
      <Button
        type="button"
        size="sm"
        variant="outline"
        disabled={dirty || check.isPending || list.length === 0}
        onClick={() => {
          check.mutate(list)
        }}
      >
        {check.isPending ? <LevelrailLoader size="row" decorative /> : null}
        {t('pathCheck.run')}
      </Button>
      {verdict ? (
        <p className="text-xs" role="status">
          {verdict.app_deploys
            ? t('pathCheck.deploys')
            : t('pathCheck.skips', { reason: verdict.reason ?? '' })}
        </p>
      ) : null}
      {check.error ? (
        <p className="text-xs text-destructive" role="alert">
          {check.error.message}
        </p>
      ) : null}
    </div>
  )
}

// ref: 40310411da36
