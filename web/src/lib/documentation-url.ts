const DEFAULT_DOCUMENTATION_BASE_URL = 'https://docs.liteyuki.org/s/ed4af933-2ca6-49a8-a2d6-9a4ab245392f'

function documentationBaseUrl() {
  const configured = String(import.meta.env.VITE_DOCS_BASE_URL || DEFAULT_DOCUMENTATION_BASE_URL).trim()
  try {
    const url = new URL(configured)
    if (url.protocol === 'http:' || url.protocol === 'https:')
      return url.toString().replace(/\/+$/, '')
  }
  catch {
    // Invalid public build configuration falls back to the official Outline documentation share.
  }
  return DEFAULT_DOCUMENTATION_BASE_URL
}

export function documentationHomeUrl(_language?: string) {
  return documentationBaseUrl()
}

export function mcpDocumentationUrl(_language?: string) {
  return `${documentationBaseUrl()}/doc/211-mcp-ASn6zh4Con`
}
