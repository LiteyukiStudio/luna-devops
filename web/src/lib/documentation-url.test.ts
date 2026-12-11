import { describe, expect, it } from 'vitest'
import { documentationHomeUrl, mcpDocumentationUrl } from './documentation-url'

const OUTLINE_SHARE_ROOT = 'https://docs.liteyuki.org/s/ed4af933-2ca6-49a8-a2d6-9a4ab245392f'

describe('documentationHomeUrl', () => {
  it('routes all languages to the official Outline documentation root', () => {
    expect(documentationHomeUrl('zh-CN')).toBe(OUTLINE_SHARE_ROOT)
    expect(documentationHomeUrl('zh-TW')).toBe(OUTLINE_SHARE_ROOT)
    expect(documentationHomeUrl('en-US')).toBe(OUTLINE_SHARE_ROOT)
    expect(documentationHomeUrl('ja-JP')).toBe(OUTLINE_SHARE_ROOT)
  })
})

describe('mcpDocumentationUrl', () => {
  it('routes all languages to the Outline MCP integration guide', () => {
    expect(mcpDocumentationUrl('zh-CN')).toBe(`${OUTLINE_SHARE_ROOT}/doc/211-mcp-ASn6zh4Con`)
    expect(mcpDocumentationUrl('en-US')).toBe(`${OUTLINE_SHARE_ROOT}/doc/211-mcp-ASn6zh4Con`)
  })
})
