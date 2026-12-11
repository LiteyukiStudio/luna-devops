package docs

import (
	"embed"
	"encoding/json"
	"path"
	"sort"
	"strings"
	"sync"
	"unicode"
)

//go:embed all:snapshot
var embeddedSnapshotFS embed.FS

const (
	defaultOutlineShareURL = "https://docs.liteyuki.org/s/ed4af933-2ca6-49a8-a2d6-9a4ab245392f"
	snapshotFilePath       = "snapshot/outline.json"
	maxDocReadRunes        = 8000
	maxSnippetRunes        = 320
	defaultSearchHits      = 8
)

type DocSearchHit struct {
	Path    string `json:"path"`
	Title   string `json:"title"`
	Heading string `json:"heading,omitempty"`
	URL     string `json:"url"`
	Snippet string `json:"snippet"`
	Score   int    `json:"score"`
}

type DocTreeItem struct {
	Path  string `json:"path"`
	Title string `json:"title"`
	URL   string `json:"url"`
}

type DocReadResult struct {
	NextOffset *int          `json:"nextOffset,omitempty"`
	Path       string        `json:"path,omitempty"`
	Title      string        `json:"title,omitempty"`
	URL        string        `json:"url,omitempty"`
	Content    string        `json:"content,omitempty"`
	Directory  []DocTreeItem `json:"directory,omitempty"`
	Offset     int           `json:"offset,omitempty"`
	TotalChars int           `json:"totalChars,omitempty"`
}

type outlineSnapshot struct {
	Source    string            `json:"source"`
	ShareID   string            `json:"shareId"`
	ShareURL  string            `json:"shareUrl"`
	Digest    string            `json:"digest"`
	Documents []outlineDocument `json:"documents"`
}

type outlineDocument struct {
	ID    string `json:"id"`
	Slug  string `json:"slug"`
	Path  string `json:"path"`
	Title string `json:"title"`
	URL   string `json:"url"`
	Text  string `json:"text"`
}

type indexedDoc struct {
	ID       string
	Slug     string
	RelPath  string
	Title    string
	URL      string
	Body     string
	Sections []indexedSection
}

type indexedSection struct {
	Heading string
	Content string
}

var (
	indexMu   sync.RWMutex
	indexed   bool
	shareBase string
	allDocs   []indexedDoc
	byKey     map[string]indexedDoc
)

func ensureDocsIndexed() {
	indexMu.RLock()
	if indexed {
		indexMu.RUnlock()
		return
	}
	indexMu.RUnlock()

	indexMu.Lock()
	defer indexMu.Unlock()
	if indexed {
		return
	}
	raw, err := embeddedSnapshotFS.ReadFile(snapshotFilePath)
	if err != nil {
		resetIndexLocked(outlineSnapshot{})
		return
	}
	var snap outlineSnapshot
	if err := json.Unmarshal(raw, &snap); err != nil {
		resetIndexLocked(outlineSnapshot{})
		return
	}
	resetIndexLocked(snap)
}

// LoadSnapshotForTest 允许测试注入内存中的 Outline 快照，避免依赖外部网络或构建产物。
func LoadSnapshotForTest(raw []byte) error {
	var snap outlineSnapshot
	if err := json.Unmarshal(raw, &snap); err != nil {
		return err
	}
	indexMu.Lock()
	defer indexMu.Unlock()
	resetIndexLocked(snap)
	return nil
}

// ResetSnapshotForTest 将文档索引恢复为内嵌快照，供测试清理使用。
func ResetSnapshotForTest() {
	indexMu.Lock()
	defer indexMu.Unlock()
	indexed = false
	allDocs = nil
	byKey = nil
	shareBase = ""
}

func resetIndexLocked(snap outlineSnapshot) {
	shareBase = strings.TrimRight(strings.TrimSpace(snap.ShareURL), "/")
	if shareBase == "" {
		shareBase = defaultOutlineShareURL
	}
	allDocs = make([]indexedDoc, 0, len(snap.Documents))
	byKey = make(map[string]indexedDoc, len(snap.Documents)*3)
	for _, rawDoc := range snap.Documents {
		relPath := strings.Trim(path.Clean("/"+strings.TrimSpace(rawDoc.Path)), "/")
		if relPath == "" || relPath == "." {
			relPath = strings.TrimSpace(rawDoc.Slug)
		}
		if relPath == "" {
			continue
		}
		body := strings.TrimSpace(strings.ReplaceAll(rawDoc.Text, "\r\n", "\n"))
		title := strings.TrimSpace(rawDoc.Title)
		if title == "" {
			title = extractTitle(body, relPath)
		}
		docURL := strings.TrimSpace(rawDoc.URL)
		if docURL == "" && rawDoc.Slug != "" {
			docURL = shareBase + "/doc/" + strings.TrimPrefix(rawDoc.Slug, "/")
		}
		doc := indexedDoc{
			ID:       strings.TrimSpace(rawDoc.ID),
			Slug:     strings.TrimSpace(rawDoc.Slug),
			RelPath:  relPath,
			Title:    title,
			URL:      docURL,
			Body:     body,
			Sections: splitSections(body, title),
		}
		allDocs = append(allDocs, doc)
		byKey[relPath] = doc
		if doc.Slug != "" {
			byKey[doc.Slug] = doc
		}
		if doc.ID != "" {
			byKey[doc.ID] = doc
		}
	}
	indexed = true
}

func NormalizeLocale(locale string) string {
	lower := strings.ToLower(strings.TrimSpace(locale))
	if strings.HasPrefix(lower, "en") {
		return "en"
	}
	return "zh"
}

func resolveDocURL(baseURL string, doc indexedDoc) string {
	override := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if override != "" && doc.Slug != "" {
		return override + "/doc/" + strings.TrimPrefix(doc.Slug, "/")
	}
	if doc.URL != "" {
		return doc.URL
	}
	base := shareBase
	if base == "" {
		base = defaultOutlineShareURL
	}
	if doc.Slug != "" {
		return base + "/doc/" + strings.TrimPrefix(doc.Slug, "/")
	}
	return base
}

func Search(query, _ string, baseURL string, limit int) []DocSearchHit {
	ensureDocsIndexed()
	if limit <= 0 {
		limit = defaultSearchHits
	}
	if limit > 20 {
		limit = 20
	}
	tokens := tokenizeQuery(query)
	if len(tokens) == 0 {
		return []DocSearchHit{}
	}

	indexMu.RLock()
	docsCopy := allDocs
	indexMu.RUnlock()

	var hits []DocSearchHit
	for _, doc := range docsCopy {
		titleLower := strings.ToLower(doc.Title)
		pathLower := strings.ToLower(doc.RelPath)
		for _, sec := range doc.Sections {
			headingLower := strings.ToLower(sec.Heading)
			bodyLower := strings.ToLower(sec.Content)
			score := 0
			for _, tok := range tokens {
				if strings.Contains(titleLower, tok) {
					score += 6
				}
				if strings.Contains(headingLower, tok) {
					score += 5
				}
				if strings.Contains(pathLower, tok) {
					score += 3
				}
				if cnt := strings.Count(bodyLower, tok); cnt > 0 {
					if cnt > 4 {
						cnt = 4
					}
					score += cnt * 2
				}
			}
			if score > 0 {
				hits = append(hits, DocSearchHit{
					Path:    doc.RelPath,
					Title:   doc.Title,
					Heading: sec.Heading,
					URL:     resolveDocURL(baseURL, doc),
					Snippet: truncateRunes(strings.TrimSpace(sec.Content), maxSnippetRunes),
					Score:   score,
				})
			}
		}
	}

	sort.Slice(hits, func(i, j int) bool {
		if hits[i].Score != hits[j].Score {
			return hits[i].Score > hits[j].Score
		}
		return hits[i].Path < hits[j].Path
	})
	if len(hits) > limit {
		hits = hits[:limit]
	}
	return hits
}

func Read(docPath, _ string, baseURL string, offset int) (DocReadResult, bool) {
	ensureDocsIndexed()
	cleaned := strings.Trim(path.Clean("/"+strings.TrimSpace(docPath)), "/")
	cleaned = strings.TrimSuffix(strings.TrimSuffix(cleaned, ".mdx"), ".md")
	cleaned = strings.TrimPrefix(cleaned, "zh/")
	cleaned = strings.TrimPrefix(cleaned, "en/")

	indexMu.RLock()
	docsCopy := allDocs
	keyMap := byKey
	indexMu.RUnlock()

	if cleaned == "" || cleaned == "." {
		items := make([]DocTreeItem, 0, len(docsCopy))
		for _, doc := range docsCopy {
			items = append(items, DocTreeItem{
				Path:  doc.RelPath,
				Title: doc.Title,
				URL:   resolveDocURL(baseURL, doc),
			})
		}
		return DocReadResult{Directory: items}, true
	}

	doc, ok := keyMap[cleaned]
	if !ok {
		prefix := cleaned + "/"
		var subItems []DocTreeItem
		for _, candidate := range docsCopy {
			if strings.HasPrefix(candidate.RelPath, prefix) {
				subItems = append(subItems, DocTreeItem{
					Path:  candidate.RelPath,
					Title: candidate.Title,
					URL:   resolveDocURL(baseURL, candidate),
				})
			}
		}
		if len(subItems) > 0 {
			return DocReadResult{Directory: subItems}, true
		}
		return DocReadResult{}, false
	}

	runes := []rune(doc.Body)
	if offset < 0 {
		offset = 0
	}
	if offset > len(runes) {
		offset = len(runes)
	}
	end := offset + maxDocReadRunes
	var nextOffset *int
	if end < len(runes) {
		next := end
		nextOffset = &next
	} else {
		end = len(runes)
	}

	return DocReadResult{
		Path:       doc.RelPath,
		Title:      doc.Title,
		URL:        resolveDocURL(baseURL, doc),
		Content:    string(runes[offset:end]),
		Offset:     offset,
		NextOffset: nextOffset,
		TotalChars: len(runes),
	}, true
}

func extractTitle(body, fallback string) string {
	for _, line := range strings.Split(body, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "# ") {
			return strings.TrimSpace(strings.TrimPrefix(trimmed, "# "))
		}
	}
	return fallback
}

func splitSections(body, fallbackHeading string) []indexedSection {
	lines := strings.Split(body, "\n")
	var sections []indexedSection
	currentHeading := fallbackHeading
	var buf []string
	flush := func() {
		text := strings.TrimSpace(strings.Join(buf, "\n"))
		if text != "" {
			sections = append(sections, indexedSection{Heading: currentHeading, Content: text})
		}
		buf = buf[:0]
	}
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "## ") || strings.HasPrefix(trimmed, "### ") {
			flush()
			currentHeading = strings.TrimSpace(strings.TrimLeft(trimmed, "#"))
			continue
		}
		buf = append(buf, line)
	}
	flush()
	if len(sections) == 0 && strings.TrimSpace(body) != "" {
		sections = append(sections, indexedSection{Heading: fallbackHeading, Content: strings.TrimSpace(body)})
	}
	return sections
}

func tokenizeQuery(query string) []string {
	lower := strings.ToLower(strings.TrimSpace(query))
	if lower == "" {
		return nil
	}
	seen := map[string]bool{}
	var out []string
	add := func(tok string) {
		tok = strings.TrimSpace(tok)
		if tok == "" || seen[tok] {
			return
		}
		seen[tok] = true
		out = append(out, tok)
	}

	var asciiBuf []rune
	var cjkRunes []rune
	flushASCII := func() {
		if len(asciiBuf) >= 2 {
			word := string(asciiBuf)
			add(word)
			switch word {
			case "k8s":
				add("kubernetes")
			case "pat":
				add("令牌")
				add("token")
			case "pvc":
				add("数据卷")
				add("volume")
			case "hpa":
				add("自动扩缩容")
				add("autoscaling")
			}
		}
		asciiBuf = asciiBuf[:0]
	}
	flushCJK := func() {
		if len(cjkRunes) == 1 {
			add(string(cjkRunes))
		} else if len(cjkRunes) >= 2 {
			for i := 0; i < len(cjkRunes)-1; i++ {
				add(string(cjkRunes[i : i+2]))
			}
		}
		cjkRunes = cjkRunes[:0]
	}

	for _, r := range lower {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_':
			flushCJK()
			asciiBuf = append(asciiBuf, r)
		case unicode.Is(unicode.Han, r):
			flushASCII()
			cjkRunes = append(cjkRunes, r)
		default:
			flushASCII()
			flushCJK()
		}
	}
	flushASCII()
	flushCJK()
	return out
}

func truncateRunes(s string, max int) string {
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	return string(runes[:max]) + "…"
}
