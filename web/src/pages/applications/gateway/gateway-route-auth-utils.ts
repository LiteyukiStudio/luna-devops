export function parseGatewayBypassPathsText(raw: string): string[] {
  const seen = new Set<string>()
  const out: string[] = []
  for (const line of raw.split('\n')) {
    const trimmed = line.trim()
    if (!trimmed || seen.has(trimmed))
      continue
    seen.add(trimmed)
    out.push(trimmed)
  }
  return out
}

export function validateGatewayBypassPathsText(raw: string): boolean {
  const paths = parseGatewayBypassPathsText(raw)
  if (paths.length > 20)
    return false
  for (const item of paths) {
    if (item.length > 256 || !item.startsWith('/') || item === '/')
      return false
    if (/[\s?#\\]/.test(item))
      return false
    const lower = item.toLowerCase()
    if (lower.includes('%2e') || lower.includes('%2f') || lower.includes('%5c'))
      return false
    if (lower === '/.luna-auth' || lower.startsWith('/.luna-auth/'))
      return false
    if (item.split('/').some(seg => seg === '.' || seg === '..'))
      return false
  }
  return true
}
