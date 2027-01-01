import type { ProxyRelease, ProxyRepo } from '../../../queries/proxyRepos'

// The text someone pastes into a pull request. Verdict words come from the caller.
export function reportMarkdown(
  repo: ProxyRepo,
  release: ProxyRelease,
  verdict: string,
): string {
  const head = `**${repo.name}** (${repo.engine}, \`${repo.branch}:${repo.path || '.'}\`) at \`${release.commit.slice(0, 8)}\`: ${verdict}`
  const lines = release.findings.map((f) => {
    const at = f.file
      ? `\`${f.line ? `${f.file}:${String(f.line)}` : f.file}\` `
      : ''
    return `- ${at}${f.message}`
  })
  return lines.length ? `${head}\n\n${lines.join('\n')}\n` : `${head}\n`
}

// ref: f44b3a462951
