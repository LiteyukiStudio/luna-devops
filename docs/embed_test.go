package docs_test

import (
	"strings"
	"testing"

	"github.com/LiteyukiStudio/devops/docs"
)

const testOutlineSnapshot = `{
  "source": "outline",
  "shareId": "test-share",
  "shareUrl": "https://docs.liteyuki.org/s/test-share",
  "digest": "abcdef1234567890",
  "documents": [
    {
      "id": "doc-mcp",
      "slug": "211-mcp-ASn6zh4Con",
      "path": "02-iaofcVb61d/211-mcp-ASn6zh4Con",
      "title": "2.11 MCP 接入指南",
      "url": "https://docs.liteyuki.org/s/test-share/doc/211-mcp-ASn6zh4Con",
      "text": "通过 Streamable HTTP MCP 网关接入 Luna DevOps。\n\n## 认证方式\n\n支持 Bearer PAT 与 OAuth 2.0 PKCE。"
    },
    {
      "id": "doc-helm",
      "slug": "11-kubernetes-helm-NRcM6JshDF",
      "path": "01-bG2KudBVjz/11-kubernetes-helm-NRcM6JshDF",
      "title": "1.1 Kubernetes (Helm) 部署",
      "url": "https://docs.liteyuki.org/s/test-share/doc/11-kubernetes-helm-NRcM6JshDF",
      "text": "使用 Helm 在 Kubernetes 集群中部署 Luna DevOps。"
    }
  ]
}`

func TestSearchAndReadOutlineSnapshot(t *testing.T) {
	t.Cleanup(docs.ResetSnapshotForTest)
	if err := docs.LoadSnapshotForTest([]byte(testOutlineSnapshot)); err != nil {
		t.Fatalf("LoadSnapshotForTest: %v", err)
	}

	hits := docs.Search("MCP OAuth", "zh", "", 5)
	if len(hits) == 0 {
		t.Fatal("expected hits for MCP OAuth")
	}
	if hits[0].Path != "02-iaofcVb61d/211-mcp-ASn6zh4Con" {
		t.Fatalf("unexpected hit path: %s", hits[0].Path)
	}
	if hits[0].URL != "https://docs.liteyuki.org/s/test-share/doc/211-mcp-ASn6zh4Con" {
		t.Fatalf("unexpected hit url: %s", hits[0].URL)
	}

	readByPath, ok := docs.Read("02-iaofcVb61d/211-mcp-ASn6zh4Con", "zh", "", 0)
	if !ok || !strings.Contains(readByPath.Content, "Streamable HTTP MCP") {
		t.Fatalf("Read by path failed: ok=%v res=%+v", ok, readByPath)
	}

	readBySlug, ok := docs.Read("211-mcp-ASn6zh4Con", "en", "", 0)
	if !ok || readBySlug.Title != "2.11 MCP 接入指南" {
		t.Fatalf("Read by slug failed: ok=%v res=%+v", ok, readBySlug)
	}

	dir, ok := docs.Read("", "zh", "", 0)
	if !ok || len(dir.Directory) != 2 {
		t.Fatalf("Read root directory failed: ok=%v len=%d", ok, len(dir.Directory))
	}

	subDir, ok := docs.Read("01-bG2KudBVjz", "zh", "", 0)
	if !ok || len(subDir.Directory) != 1 {
		t.Fatalf("Read sub directory failed: ok=%v len=%d", ok, len(subDir.Directory))
	}
}
