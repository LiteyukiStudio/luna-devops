// 构建期同步 Outline 公开文档快照进 Agent 包，供 search_docs / list_docs / read_doc 离线检索；
// 文档版本随 Agent 构建固定，不在运行时访问 Outline。
import { execFileSync } from "node:child_process"
import { cpSync, existsSync, mkdirSync, readFileSync, rmSync } from "node:fs"
import { dirname, join, relative } from "node:path"
import { fileURLToPath } from "node:url"

const packageRoot = join(dirname(fileURLToPath(import.meta.url)), "..")
const repoRoot = join(packageRoot, "..")
const fetchScript = join(repoRoot, "scripts", "fetch-outline-docs.mjs")
const sharedSnapshot = join(repoRoot, "docs", "snapshot", "outline.json")
const targetRoot = join(packageRoot, "knowledge", "docs")
const targetSnapshot = join(targetRoot, "outline.json")

const forceRefresh = process.argv.includes("--refresh") || process.env.OUTLINE_DOCS_REFRESH === "1"

if (forceRefresh || !existsSync(sharedSnapshot)) {
  if (!existsSync(fetchScript))
    throw new Error(`Outline fetch script not found: ${fetchScript}`)
  execFileSync(process.execPath, [fetchScript, "--out", sharedSnapshot], {
    stdio: "inherit",
    env: process.env,
  })
}

if (!existsSync(sharedSnapshot))
  throw new Error(`Outline docs snapshot not found: ${sharedSnapshot}`)

const snapshot = JSON.parse(readFileSync(sharedSnapshot, "utf8")) as {
  digest?: string
  documents?: unknown[]
}
if (!Array.isArray(snapshot.documents) || snapshot.documents.length === 0)
  throw new Error(`Outline docs snapshot is empty: ${sharedSnapshot}`)

rmSync(targetRoot, { force: true, recursive: true })
mkdirSync(targetRoot, { recursive: true })
cpSync(sharedSnapshot, targetSnapshot)

console.log(`bundled ${snapshot.documents.length} Outline docs (digest=${snapshot.digest ?? "unknown"}) into ${relative(packageRoot, targetSnapshot)}`)
