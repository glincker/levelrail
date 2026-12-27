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
  type NewAppEdits,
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

type PackageLayout = Pick<
  WorkspacePackage,
  'name' | 'dir' | 'tool' | 'dockerfile' | 'build_command' | 'publish_dir'
>

/** Nx shares one root package.json, so its apps build from the root. */
export function packageBaseDirectory(pkg: PackageLayout): string {
  return pkg.tool === 'nx' && (pkg.dockerfile || pkg.build_command)
    ? ''
    : pkg.dir
}

/** Prefill for an Nx app without a Dockerfile; the operator reviews it. */
export function nxStaticBuild(pkg: PackageLayout) {
  if (pkg.build_command) {
    return { command: pkg.build_command, publish: pkg.publish_dir ?? '' }
  }
  // The name comes from the repository and ends up in a shell command.
  const safe = /^[A-Za-z0-9][A-Za-z0-9._-]*$/.test(pkg.name)
  return {
    command: safe ? `npx nx build ${pkg.name}` : '',
    publish: `dist/${pkg.dir}`,
  }
}

/** Edits that make an Nx app build as the server read it from project.json. */
export function packageBuildEdits(pkg: PackageLayout): Partial<NewAppEdits> {
  if (pkg.dockerfile || !pkg.build_command) return {}
  return {
    name: pkg.name,
    buildType: 'static',
    dockerfilePath: '',
    baseDirectory: '',
    buildCommand: pkg.build_command,
    publishDir: pkg.publish_dir ?? '',
  }
}

/** Analyzes a package from its build root; creates nothing. */
export async function analyzePackage(
  source: GitRepoSourceValue,
  pkg: WorkspacePackage,
): Promise<ImportAnalysis> {
  const base = packageBaseDirectory(pkg)
  const analysis = await analyzeImport({
    repo_url: source.repoUrl,
    ref: source.branch || undefined,
    token: source.token,
    base_directory: base || undefined,
    dockerfile_path: pkg.dockerfile || undefined,
    build_type: pkg.dockerfile
      ? 'dockerfile'
      : pkg.build_command
        ? 'static'
        : undefined,
  })
  // A root analysis is named after the repository, the same for every app.
  if (base !== '' || !(pkg.dockerfile || pkg.build_command)) return analysis
  return { ...analysis, name: { ...analysis.name, value: pkg.name } }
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
  const edits = {
    ...editsFromAnalysis(analysis),
    ...packageBuildEdits(pkg),
    env,
  }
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
