#!/usr/bin/env node
// 构建期从 Outline 公开分享集合拉取 Luna DevOps 文档树与 Markdown 正文，生成统一静态快照，
// 供 Go MCP (docs/embed.go) 与 Luna Agent (knowledge/docs) 离线检索，不在运行时访问 Outline。
import { createHash } from "node:crypto"
import { mkdirSync, writeFileSync } from "node:fs"
import { dirname, resolve } from "node:path"
import { fileURLToPath } from "node:url"

const DEFAULT_SHARE_URL = "https://docs.liteyuki.org/s/ed4af933-2ca6-49a8-a2d6-9a4ab245392f"
const REQUEST_TIMEOUT_MS = 20_000
const FETCH_CONCURRENCY = 6
const MAX_RETRIES = 3

const rootDir = resolve(dirname(fileURLToPath(import.meta.url)), "..")
const defaultOutputPath = resolve(rootDir, "docs/snapshot/outline.json")

function parseArgs(argv) {
  let shareUrl = process.env.OUTLINE_DOCS_SHARE_URL || DEFAULT_SHARE_URL
  let outputPath = process.env.OUTLINE_DOCS_OUTPUT || defaultOutputPath
  for (let i = 0; i < argv.length; i++) {
    if (argv[i] === "--share-url" && argv[i + 1]) {
      shareUrl = argv[++i]
    } else if (argv[i] === "--out" && argv[i + 1]) {
      outputPath = resolve(argv[++i])
    }
  }
  return { shareUrl: shareUrl.replace(/\/+$/u, ""), outputPath }
}

function parseShareUrl(shareUrl) {
  const parsed = new URL(shareUrl)
  const match = parsed.pathname.match(/^\/s\/([^/]+)$/u)
  if (!match) {
    throw new Error(`Invalid Outline share URL (expected https://<host>/s/<shareId>): ${shareUrl}`)
  }
  return {
    origin: parsed.origin,
    shareId: match[1],
    shareUrl: `${parsed.origin}/s/${match[1]}`,
  }
}

async function postJson(url, body, attempt = 1) {
  const controller = new AbortController()
  const timer = setTimeout(() => controller.abort(), REQUEST_TIMEOUT_MS)
  try {
    const response = await fetch(url, {
      method: "POST",
      headers: {
        "Content-Type": "application/json",
        "Accept": "application/json",
      },
      body: JSON.stringify(body),
      signal: controller.signal,
    })
    if (!response.ok) {
      const text = await response.text().catch(() => "")
      throw new Error(`HTTP ${response.status} from ${url}: ${text.slice(0, 240)}`)
    }
    return await response.json()
  } catch (error) {
    if (attempt < MAX_RETRIES) {
      await new Promise(resolveWait => setTimeout(resolveWait, 400 * attempt))
      return postJson(url, body, attempt + 1)
    }
    throw error
  } finally {
    clearTimeout(timer)
  }
}

function slugFromOutlineUrl(outlinePath, fallbackId) {
  const cleaned = String(outlinePath || "").replace(/^\/doc\//u, "").replace(/^\/+/u, "")
  return cleaned || fallbackId
}

function buildPublicDocUrl(shareUrl, outlinePath, fallbackId) {
  const slug = slugFromOutlineUrl(outlinePath, fallbackId)
  return `${shareUrl}/doc/${slug}`
}

async function mapWithConcurrency(items, concurrency, mapper) {
  const results = new Array(items.length)
  let nextIndex = 0
  async function worker() {
    while (nextIndex < items.length) {
      const current = nextIndex++
      results[current] = await mapper(items[current], current)
    }
  }
  const workers = Array.from({ length: Math.min(concurrency, items.length) }, () => worker())
  await Promise.all(workers)
  return results
}

async function main() {
  const { shareUrl: rawShareUrl, outputPath } = parseArgs(process.argv.slice(2))
  const { origin, shareId, shareUrl } = parseShareUrl(rawShareUrl)

  const shareInfo = await postJson(`${origin}/api/shares.info`, { id: shareId })
  const sharedTree = shareInfo?.data?.sharedTree
  if (!sharedTree || !Array.isArray(sharedTree.children)) {
    throw new Error(`Outline share ${shareUrl} did not return a valid sharedTree`)
  }

  const flatNodes = []
  function collectTree(nodes, parentSegments = []) {
    return (nodes || []).map((node) => {
      const slug = slugFromOutlineUrl(node.url, node.id)
      const pathSegments = [...parentSegments, slug]
      const docPath = pathSegments.join("/")
      const publicUrl = buildPublicDocUrl(shareUrl, node.url, node.id)
      const entry = {
        id: String(node.id),
        slug,
        path: docPath,
        title: String(node.title || slug),
        url: publicUrl,
      }
      flatNodes.push(entry)
      const children = collectTree(node.children || [], pathSegments)
      return {
        ...entry,
        children,
      }
    })
  }

  const tree = collectTree(sharedTree.children)
  if (!flatNodes.length) {
    throw new Error(`Outline share ${shareUrl} returned 0 documents`)
  }

  const documents = await mapWithConcurrency(flatNodes, FETCH_CONCURRENCY, async (node) => {
    const info = await postJson(`${origin}/api/documents.info`, {
      id: node.id,
      shareId,
    })
    const doc = info?.data
    if (!doc || typeof doc.text !== "string") {
      throw new Error(`Outline document ${node.id} (${node.title}) returned invalid payload`)
    }
    return {
      id: node.id,
      slug: node.slug,
      path: node.path,
      title: String(doc.title || node.title),
      url: node.url,
      text: doc.text.replace(/\r\n/gu, "\n"),
    }
  })

  const digestHash = createHash("sha256")
  for (const doc of documents) {
    digestHash
      .update(doc.id).update("\0")
      .update(doc.path).update("\0")
      .update(doc.title).update("\0")
      .update(doc.text).update("\0")
  }

  const snapshot = {
    source: "outline",
    shareId,
    shareUrl,
    collectionTitle: String(sharedTree.title || "Luna DevOps"),
    digest: digestHash.digest("hex").slice(0, 16),
    fetchedAt: new Date().toISOString(),
    tree,
    documents,
  }

  mkdirSync(dirname(outputPath), { recursive: true })
  writeFileSync(outputPath, `${JSON.stringify(snapshot, null, 2)}\n`, "utf8")
  console.log(`fetched ${documents.length} Outline docs (digest=${snapshot.digest}) -> ${outputPath}`)
}

main().catch((error) => {
  console.error(`[fetch-outline-docs] ${error instanceof Error ? error.message : String(error)}`)
  process.exit(1)
})
