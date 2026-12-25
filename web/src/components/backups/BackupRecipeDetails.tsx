import { useTranslation } from 'react-i18next'
import type { BackupRecipe } from '../../types/backupProtection'

/** Everything a recipe would do, commands included, so it can be reviewed before it is applied. */
export function BackupRecipeDetails({ recipe }: { recipe: BackupRecipe }) {
  const { t } = useTranslation('backups')
  const excludes = recipe.excludes ?? []
  const steps = recipe.after_restore ?? []
  const hooks = [
    { label: t('policy.preHook'), command: recipe.pre_hook },
    { label: t('policy.postHook'), command: recipe.post_hook },
  ].filter((h) => h.command)

  return (
    <div className="space-y-3 text-xs">
      {excludes.length > 0 ? (
        <div className="space-y-1">
          <p className="font-medium">{t('recipe.excludes')}</p>
          <ul className="space-y-1">
            {excludes.map((e) => (
              <li key={e.path} className="flex justify-between gap-2">
                <span className="min-w-0 font-mono break-all">{e.path}</span>
                <span className="shrink-0 text-muted-foreground">
                  {t(`recipe.kind.${e.kind}`, { defaultValue: e.kind })}
                </span>
              </li>
            ))}
          </ul>
        </div>
      ) : null}
      {recipe.pause ? (
        <p>
          {t('recipe.pause')}
          {recipe.sqlite_path ? (
            <>
              {' '}
              {t('recipe.sqlite')}{' '}
              <span className="font-mono break-all">{recipe.sqlite_path}</span>
            </>
          ) : null}
        </p>
      ) : null}
      {hooks.length > 0 ? (
        <div className="space-y-2">
          <p className={recipe.hooks_kept ? undefined : 'text-tone-warning'}>
            {recipe.hooks_kept
              ? t('recipe.hooksKept')
              : t('recipe.hooksWarning')}
          </p>
          <dl className="space-y-2">
            {hooks.map((h) => (
              <div key={h.label} className="space-y-1">
                <dt className="font-medium">{h.label}</dt>
                <dd>
                  <code className="block rounded-md bg-muted px-2 py-1 font-mono break-all">
                    {h.command}
                  </code>
                </dd>
              </div>
            ))}
          </dl>
        </div>
      ) : null}
      {steps.length > 0 ? (
        <div className="space-y-1">
          <p className="font-medium">{t('recipe.afterRestore')}</p>
          <ul className="list-disc space-y-1 pl-4 text-muted-foreground">
            {steps.map((step) => (
              <li key={step}>
                {t(`recipe.step.${step}`, { defaultValue: step })}
              </li>
            ))}
          </ul>
        </div>
      ) : null}
    </div>
  )
}

// ref: 99aab057f5b9
