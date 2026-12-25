import {
  analyzeImport,
  type AnalyzeEnvKey,
  type ImportAnalysis,
  type WorkspacePackage,
} from '../queries/importAnalyze'
import { setGitDeploySettings } from '../queries/gitDeploySettings'
import type { GitRepoSourceValue } from '../components/GitRepoSourcePicker'
import {
  ApplyStepError,
  applyNewApp,
  editsFromAnalysis,
  missingRequiredEnv,
  type ApplyResult,
} from './newApp'

export type PackageAppStatus =
  'idle' | 'analyzing' | 'needsEnv' | 'creating' | 'done' | 'failed'

export interface PackageAppState {
  status: PackageAppStatus
  appName?: string
  deployId?: string
  message?: string
  /** Kept so a package is never analyzed twice. */
  analysis?: ImportAnalysis
  /** Required variables the operator is asked for before the app exists. */
  needs?: AnalyzeEnvKey[]
  /** The app record exists, so creating it again would be wrong. */
  appCreated?: boolean
}

/** Analyzes a package from its own directory; creates nothing. */
export function analyzePackage(
  source: GitRepoSourceValue,
  pkg: WorkspacePackage,
): Promise<ImportAnalysis> {
  return analyzeImport({
    repo_url: source.repoUrl,
    ref: source.branch || undefined,
    token: source.token,
    base_directory: pkg.dir,
    dockerfile_path: pkg.dockerfile || undefined,
    build_type: pkg.dockerfile ? 'dockerfile' : undefined,
  })
}

/** Required variables of a package that no database of its own provides. */
export function packageMissingEnv(analysis: ImportAnalysis): AnalyzeEnvKey[] {
  const missing = new Set(
    missingRequiredEnv(analysis, editsFromAnalysis(analysis)),
  )
  return analysis.env.filter((k) => missing.delete(k.key))
}

/**
 * Creates one app for an analyzed workspace package with the same flow as a
 * single import, then limits pushes to the package's watch paths so a
 * sibling's change does not redeploy it.
 */
export async function createPackageApp(
  source: GitRepoSourceValue,
  pkg: WorkspacePackage,
  analysis: ImportAnalysis,
  env: Record<string, string> = {},
): Promise<ApplyResult> {
  const edits = { ...editsFromAnalysis(analysis), env }
  const result = await applyNewApp(analysis, source, edits)
  if (pkg.watch_paths.length > 0) {
    try {
      await setGitDeploySettings(result.appName, {
        deploy_paths: pkg.watch_paths,
      })
    } catch (err) {
      // The app exists by now, so a retry must not create it again.
      throw new ApplyStepError('source', err, true)
    }
  }
  return result
}
