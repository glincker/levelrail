import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import type {
  AnalyzeEnvKey,
  ImportAnalysis,
  WorkspacePackage,
} from '../../queries/importAnalyze'
import { editsFromAnalysis, missingRequiredEnv } from '../../lib/newApp'

/** Required variables of one workspace package, asked before it is created. */
export default function PackageEnvFields({
  pkg,
  analysis,
  needs,
  values,
  busy,
  onChange,
  onCreate,
}: {
  pkg: WorkspacePackage
  analysis: ImportAnalysis | undefined
  needs: AnalyzeEnvKey[]
  values: Record<string, string>
  busy: boolean
  onChange: (key: string, value: string) => void
  onCreate: () => void
}) {
  const { t } = useTranslation('newApp')
  const complete =
    analysis !== undefined &&
    missingRequiredEnv(analysis, {
      ...editsFromAnalysis(analysis),
      env: values,
    }).length === 0

  return (
    <fieldset className="space-y-2 pt-1" disabled={busy}>
      <legend className="text-xs text-muted-foreground">
        {t('packages.envNeeded', { name: pkg.name })}
      </legend>
      {needs.map((k) => {
        const id = `pkg-env-${pkg.dir}-${k.key}`
        return (
          <div key={k.key} className="space-y-1">
            <Label htmlFor={id} className="font-mono text-xs">
              {k.key}
            </Label>
            <Input
              id={id}
              type={k.secret ? 'password' : 'text'}
              autoComplete={k.secret ? 'new-password' : 'off'}
              spellCheck={false}
              value={values[k.key] ?? ''}
              onChange={(e) => {
                onChange(k.key, e.target.value)
              }}
            />
          </div>
        )
      })}
      <div className="flex flex-wrap gap-2">
        <Button
          type="button"
          size="sm"
          disabled={busy || !complete}
          onClick={onCreate}
        >
          {t('packages.createOne', { name: pkg.name })}
        </Button>
        <Button
          type="button"
          size="sm"
          variant="ghost"
          disabled={busy}
          onClick={onCreate}
        >
          {t('packages.skipEnv')}
        </Button>
      </div>
      <p className="text-xs text-muted-foreground">{t('packages.skipHint')}</p>
    </fieldset>
  )
}

// ref: 4570912a980e
