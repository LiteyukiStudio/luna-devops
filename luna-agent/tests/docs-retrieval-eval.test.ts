import { describe, expect, it } from "vitest"
import { loadBundledDocsKnowledge } from "../src/knowledge/docs-knowledge.js"

// 随包 Outline 公开文档的检索回归集：常见用户问法必须在前 3 条命中对应文档，防止文档改版或分词调整后检索退化。
const zhQuestions: Array<[string, string]> = [
  ["部署配置的阶段可以填哪些", "zh/02-iaofcVb61d/23-hUKhV3Xncq"],
  ["怎么回滚到上一个版本", "zh/02-iaofcVb61d/22-BTxL92gnaq"],
  ["数据卷导出一致性怎么选", "zh/02-iaofcVb61d/25-qAotcrdAr8"],
  ["访问入口怎么配置域名和 TLS", "zh/02-iaofcVb61d/26-HlbVQQda48"],
  ["运行环境变量和密钥怎么配置", "zh/02-iaofcVb61d/24-6c3phZniR6"],
  ["部署配置怎么导出成 JSON 再导入", "zh/02-iaofcVb61d/28-mIPVgFWOMu"],
  ["账单里的费用是怎么算的", "zh/02-iaofcVb61d/213-f0zYGJbTqN"],
  ["应用市场安装模板", "zh/02-iaofcVb61d/29-tY9FNt8FY9"],
  ["发布失败怎么排查", "zh/02-iaofcVb61d/214-bsVR7bD2CZ"],
  ["怎么配置通知 Webhook", "zh/02-iaofcVb61d/212-FtLyCDmcWf"],
  ["怎么接入 MCP Server", "zh/02-iaofcVb61d/211-mcp-ASn6zh4Con"],
  ["配套 Skills 怎么加载", "zh/02-iaofcVb61d/211-mcp-ASn6zh4Con/2111-skills-uRTmWoj3Zo"],
  ["首次登录管理员账号", "zh/01-bG2KudBVjz/15-atB1XgAlge"],
  ["目标镜像模板支持哪些变量", "zh/03-3TJbR9RzKO/36-JkeKDayfdp"],
  ["镜像 tag 模板怎么写提交哈希", "zh/03-3TJbR9RzKO/36-JkeKDayfdp"],
  ["构建参数 build args 的格式", "zh/03-3TJbR9RzKO/32-TpmIWdKCl4"],
  ["构建变量和 build args 同名谁生效", "zh/03-3TJbR9RzKO/32-TpmIWdKCl4"],
  ["环境变量怎么引用另一个变量", "zh/03-3TJbR9RzKO/31-rE6Nu0Fu9r"],
  ["应用模板参数的密码是怎么自动生成的", "zh/03-3TJbR9RzKO/35-rFdEfu9dCi"],
  ["CPU 和内存配额的格式", "zh/03-3TJbR9RzKO/33-sMIJFdSRmL"],
  ["触发规则的通配符怎么匹配", "zh/03-3TJbR9RzKO/33-sMIJFdSRmL"],
]

// Outline 公开集合当前为中文单一事实源，英文查询含技术词时通过 zh 索引回退命中。
const enFallbackQuestions: Array<[string, string]> = [
  ["build args format", "zh/03-3TJbR9RzKO/32-TpmIWdKCl4"],
  ["How do I connect an MCP client", "zh/02-iaofcVb61d/211-mcp-ASn6zh4Con"],
]

describe("bundled docs retrieval regression", () => {
  const knowledge = loadBundledDocsKnowledge()

  it.each(zhQuestions)("“%s” 命中 %s", (question, docId) => {
    expect(knowledge.search(question, "zh", 3).map(item => item.docId)).toContain(docId)
  })

  it.each(enFallbackQuestions)("\"%s\" hits %s via zh fallback", (question, docId) => {
    expect(knowledge.search(question, "en", 3).map(item => item.docId)).toContain(docId)
  })

  it("reaches documents that keyword search misses by browsing the Outline tree", () => {
    const guide = knowledge.list("zh", "", 1)?.entries.find(entry => entry.type === "dir" && entry.path === "02-iaofcVb61d")
    expect(guide).toMatchObject({ label: "02 使用指南" })
    const routes = knowledge.list("zh", "02-iaofcVb61d", 1)?.entries.find(entry => entry.type === "doc" && entry.docId === "zh/02-iaofcVb61d/26-HlbVQQda48")
    expect(routes).toMatchObject({ title: "2.6 访问入口、网关鉴权与外部证书" })
    expect(knowledge.read("zh/02-iaofcVb61d/26-HlbVQQda48")?.content).toContain("域名")
  })

  it("lists every bundled Outline document from the root tree", () => {
    const docIds: string[] = []
    const walk = (path: string) => {
      for (const entry of knowledge.list("zh", path, 1)?.entries ?? []) {
        if (entry.type === "doc") docIds.push(entry.docId)
        else walk(entry.path)
      }
    }
    walk("")
    expect(docIds.length).toBeGreaterThan(20)
    expect(new Set(docIds).size).toBe(docIds.length)
    expect(docIds).toContain("zh/02-iaofcVb61d/23-hUKhV3Xncq")
  })
})
