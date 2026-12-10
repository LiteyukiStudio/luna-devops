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

export const DEFAULT_GATEWAY_OIDC_SCOPES = ['openid', 'profile', 'email']

const oidcScopeTokenPattern = /^[\x21\x23-\x5B\x5D-\x7E]{1,64}$/

export function parseGatewayOidcScopesText(raw: string): string[] {
  const seen = new Set<string>()
  const out: string[] = []
  for (const item of raw.split(/[\s,]+/)) {
    const trimmed = item.trim()
    if (!trimmed || seen.has(trimmed))
      continue
    seen.add(trimmed)
    out.push(trimmed)
  }
  if (out.length === 0)
    return [...DEFAULT_GATEWAY_OIDC_SCOPES]
  if (!seen.has('openid'))
    out.unshift('openid')
  return out
}

export function validateGatewayOidcScopesText(raw: string): boolean {
  const trimmed = raw.trim()
  if (!trimmed)
    return true
  const tokens = parseGatewayOidcScopesText(trimmed)
  if (tokens.length > 16)
    return false
  return tokens.every(token => oidcScopeTokenPattern.test(token))
}

function hasControlChar(value: string): boolean {
  for (let i = 0; i < value.length; i += 1) {
    const code = value.charCodeAt(i)
    if (code <= 0x1F || code === 0x7F)
      return true
  }
  return false
}

export function validateGatewayOidcGroupClaim(raw: string): boolean {
  const trimmed = raw.trim()
  if (!trimmed)
    return true
  if (trimmed.length > 128 || /\s/.test(trimmed) || hasControlChar(trimmed))
    return false
  return true
}

export function parseGatewayOidcAllowedGroupsText(raw: string): string[] {
  const seen = new Set<string>()
  const out: string[] = []
  for (const item of raw.split(/[,，]/)) {
    const trimmed = item.trim()
    if (!trimmed || seen.has(trimmed))
      continue
    seen.add(trimmed)
    out.push(trimmed)
  }
  return out
}

export function validateGatewayOidcAllowedGroupsText(raw: string): boolean {
  const trimmed = raw.trim()
  if (!trimmed)
    return true
  const groups = parseGatewayOidcAllowedGroupsText(trimmed)
  if (groups.length > 64)
    return false
  return groups.every(group => group.length <= 128 && !hasControlChar(group))
}

export function validateGatewayOidcIssuerUrl(raw: string): boolean {
  const trimmed = raw.trim()
  if (!trimmed || trimmed.length > 1024 || /[\s\0]/.test(trimmed))
    return false
  try {
    const parsed = new URL(trimmed)
    if (parsed.protocol !== 'http:' && parsed.protocol !== 'https:')
      return false
    if (!parsed.hostname || parsed.username || parsed.password || parsed.search || parsed.hash)
      return false
    return true
  }
  catch {
    return false
  }
}

export function buildGatewayExternalOidcCallbackUrl(
  host: string,
  domainSuffix: string,
  hostPlaceholder?: string,
  tlsMode?: string,
  clusterPublicScheme?: string,
  clusterPublicPort?: number,
): string {
  const trimmedHost = host.trim().toLowerCase().replace(/^\.+|\.+$/g, '')
  const trimmedSuffix = domainSuffix.trim().toLowerCase().replace(/^\.+|\.+$/g, '')
  let resolvedHost = trimmedHost
  if (!resolvedHost) {
    resolvedHost = (hostPlaceholder || '').trim().toLowerCase()
  }
  else if (!resolvedHost.includes('.') && trimmedSuffix) {
    resolvedHost = `${resolvedHost}.${trimmedSuffix}`
  }
  const displayHost = resolvedHost || '<host>'
  const normalizedTlsMode = (tlsMode || '').trim().toLowerCase()
  const normalizedPublicScheme = (clusterPublicScheme || '').trim().toLowerCase()
  const protocol = (normalizedTlsMode === 'http-only' && normalizedPublicScheme !== 'https') ? 'http' : 'https'
  let effectivePort = typeof clusterPublicPort === 'number' && Number.isInteger(clusterPublicPort) ? clusterPublicPort : 0
  if (protocol === 'https' && normalizedPublicScheme !== 'https' && effectivePort === 80) {
    effectivePort = 443
  }
  const needsExplicitPort = !displayHost.includes(':')
    && effectivePort > 0
    && effectivePort <= 65535
    && ((protocol === 'https' && effectivePort !== 443) || (protocol === 'http' && effectivePort !== 80))
  const authority = needsExplicitPort ? `${displayHost}:${effectivePort}` : displayHost
  return `${protocol}://${authority}/.luna-auth/oidc/callback`
}
