package volumebrowse

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestNormalizePath(t *testing.T) {
	tests := []struct {
		raw      string
		wantDisp string
		wantRel  string
		wantCode string
	}{
		{raw: "", wantDisp: "/", wantRel: "."},
		{raw: "/", wantDisp: "/", wantRel: "."},
		{raw: "///", wantDisp: "/", wantRel: "."},
		{raw: "/data/logs/", wantDisp: "/data/logs", wantRel: "data/logs"},
		{raw: "sub/dir/file name.txt", wantDisp: "/sub/dir/file name.txt", wantRel: "sub/dir/file name.txt"},
		{raw: "/-leading-dash.txt", wantDisp: "/-leading-dash.txt", wantRel: "-leading-dash.txt"},
		{raw: "/../etc/passwd", wantCode: CodePathInvalid},
		{raw: "/a/b/../c", wantCode: CodePathInvalid},
		{raw: "/./a", wantCode: CodePathInvalid},
		{raw: "/bad\x00name", wantCode: CodePathInvalid},
		{raw: "/bad\nname", wantCode: CodePathInvalid},
		{raw: strings.Repeat("a", MaxPathLength+1), wantCode: CodePathInvalid},
	}

	for _, tc := range tests {
		disp, rel, err := NormalizePath(tc.raw)
		if tc.wantCode != "" {
			if got := ErrorCode(err); got != tc.wantCode {
				t.Fatalf("NormalizePath(%q): got code %q (err=%v), want %q", tc.raw, got, err, tc.wantCode)
			}
			continue
		}
		if err != nil {
			t.Fatalf("NormalizePath(%q): unexpected error: %v", tc.raw, err)
		}
		if disp != tc.wantDisp || rel != tc.wantRel {
			t.Fatalf("NormalizePath(%q): got (%q, %q), want (%q, %q)", tc.raw, disp, rel, tc.wantDisp, tc.wantRel)
		}
	}
}

func TestBrowseDirectorySortingSymlinksAndTruncation(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("top-secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "z-dir"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "A-dir"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "b.txt"), []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "a.json"), []byte(`{"ok":true}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "secret.txt"), filepath.Join(root, "escape-link")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("A-dir", filepath.Join(root, "dir-link")); err != nil {
		t.Fatal(err)
	}

	res, err := Browse(root, "/", 500)
	if err != nil {
		t.Fatalf("Browse root failed: %v", err)
	}
	if res.Path != "/" || res.Truncated || res.TotalReturned != 6 {
		t.Fatalf("unexpected browse summary: %+v", res)
	}
	// Directories must come first, sorted case-insensitively.
	gotNames := make([]string, len(res.Entries))
	for i, e := range res.Entries {
		gotNames[i] = e.Type + ":" + e.Name
	}
	wantNames := []string{
		"dir:A-dir",
		"dir:z-dir",
		"file:a.json",
		"file:b.txt",
		"symlink:dir-link",
		"symlink:escape-link",
	}
	for i := range wantNames {
		if gotNames[i] != wantNames[i] {
			t.Fatalf("entry[%d] = %q, want %q (all=%v)", i, gotNames[i], wantNames[i], gotNames)
		}
	}
	if res.Entries[4].SymlinkTarget != "A-dir" || res.Entries[4].Readable {
		t.Fatalf("unexpected symlink metadata: %+v", res.Entries[4])
	}

	// Limit truncation.
	limited, err := Browse(root, "/", 2)
	if err != nil {
		t.Fatalf("Browse limited failed: %v", err)
	}
	if !limited.Truncated || limited.TotalReturned != 2 || len(limited.Entries) != 2 {
		t.Fatalf("expected truncated=true with 2 entries, got %+v", limited)
	}

	// Reject traversing into symlinks (both internal and external).
	for _, linkPath := range []string{"/dir-link", "/escape-link"} {
		if _, err := Browse(root, linkPath, 50); ErrorCode(err) != CodeSymlinkUnsupported {
			t.Fatalf("Browse(%q): got %q (%v), want %q", linkPath, ErrorCode(err), err, CodeSymlinkUnsupported)
		}
	}

	// Reject browsing a regular file.
	if _, err := Browse(root, "/b.txt", 50); ErrorCode(err) != CodeNotDirectory {
		t.Fatalf("Browse file: got %q, want %q", ErrorCode(err), CodeNotDirectory)
	}

	// Reject missing directory.
	if _, err := Browse(root, "/missing", 50); ErrorCode(err) != CodeNotFound {
		t.Fatalf("Browse missing: got %q, want %q", ErrorCode(err), CodeNotFound)
	}
}

func TestPreviewUTF8TruncationAndBinaryDetection(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("nope"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	// Multi-byte UTF-8 Chinese text (3 bytes per rune).
	chinese := strings.Repeat("轻雪", 20) // 40 runes = 120 bytes
	if err := os.WriteFile(filepath.Join(root, "sub", "notes.txt"), []byte(chinese), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "bin.dat"), []byte{0x89, 'P', 'N', 'G', 0x00, 0x01, 0x02}, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "secret.txt"), filepath.Join(root, "leak.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("sub", filepath.Join(root, "sublink")); err != nil {
		t.Fatal(err)
	}

	// Truncate mid-UTF-8 rune (10 bytes cuts right through the 4th rune).
	preview, err := Preview(root, "/sub/notes.txt", 10)
	if err != nil {
		t.Fatalf("Preview truncated UTF-8 failed: %v", err)
	}
	if preview.IsBinary || !preview.Truncated || preview.SizeBytes != 120 {
		t.Fatalf("expected non-binary truncated preview, got %+v", preview)
	}
	if preview.Content != "轻雪轻" {
		t.Fatalf("expected clean UTF-8 boundary trim %q, got %q", "轻雪轻", preview.Content)
	}

	// Binary file detection.
	binPreview, err := Preview(root, "/bin.dat", DefaultPreviewMaxBytes)
	if err != nil {
		t.Fatalf("Preview binary failed: %v", err)
	}
	if !binPreview.IsBinary || binPreview.Content != "" {
		t.Fatalf("expected binary preview with empty content, got %+v", binPreview)
	}

	// Directory rejected.
	if _, err := Preview(root, "/sub", DefaultPreviewMaxBytes); ErrorCode(err) != CodeIsDirectory {
		t.Fatalf("Preview dir: got %q, want %q", ErrorCode(err), CodeIsDirectory)
	}

	// Symlink leaf and intermediate symlink rejected.
	if _, err := Preview(root, "/leak.txt", DefaultPreviewMaxBytes); ErrorCode(err) != CodeSymlinkUnsupported {
		t.Fatalf("Preview symlink leaf: got %q, want %q", ErrorCode(err), CodeSymlinkUnsupported)
	}
	if _, err := Preview(root, "/sublink/notes.txt", DefaultPreviewMaxBytes); ErrorCode(err) != CodeSymlinkUnsupported {
		t.Fatalf("Preview intermediate symlink: got %q, want %q", ErrorCode(err), CodeSymlinkUnsupported)
	}
}

func TestDownloadStreamingAndSizeCap(t *testing.T) {
	root := t.TempDir()
	payload := []byte("line1\nline2\nline3\n")
	if err := os.WriteFile(filepath.Join(root, "app.log"), payload, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "dir"), 0o755); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	res, err := Download(root, "/app.log", &out, 1024)
	if err != nil {
		t.Fatalf("Download failed: %v", err)
	}
	if !bytes.Equal(out.Bytes(), payload) {
		t.Fatalf("downloaded content mismatch: got %q, want %q", out.String(), string(payload))
	}
	if res.SizeBytes != int64(len(payload)) || res.Name != "app.log" || res.Path != "/app.log" {
		t.Fatalf("unexpected download result: %+v", res)
	}

	// Exceeding maxBytes must fail before writing any bytes.
	var tooBig bytes.Buffer
	if _, err := Download(root, "/app.log", &tooBig, 4); ErrorCode(err) != CodeFileTooLarge {
		t.Fatalf("Download cap: got %q, want %q", ErrorCode(err), CodeFileTooLarge)
	}
	if tooBig.Len() != 0 {
		t.Fatalf("expected 0 bytes written when file exceeds cap, got %d", tooBig.Len())
	}

	// Directory cannot be downloaded.
	if _, err := Download(root, "/dir", &tooBig, 1024); ErrorCode(err) != CodeIsDirectory {
		t.Fatalf("Download dir: got %q, want %q", ErrorCode(err), CodeIsDirectory)
	}
}

func TestPermissionDeniedBehavior(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores POSIX 0000 mode bits")
	}
	root := t.TempDir()
	secretDir := filepath.Join(root, "locked-dir")
	secretFile := filepath.Join(root, "locked.txt")
	if err := os.Mkdir(secretDir, 0o000); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chmod(secretDir, 0o755) }()
	if err := os.WriteFile(secretFile, []byte("secret"), 0o000); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chmod(secretFile, 0o644) }()

	listing, err := Browse(root, "/", 100)
	if err != nil {
		t.Fatalf("Browse root with locked items failed: %v", err)
	}
	for _, entry := range listing.Entries {
		if entry.Readable {
			t.Fatalf("expected %s to report readable=false, got %+v", entry.Name, entry)
		}
	}
	if _, err := Browse(root, "/locked-dir", 100); ErrorCode(err) != CodePermissionDenied {
		t.Fatalf("Browse locked dir: got %q, want %q", ErrorCode(err), CodePermissionDenied)
	}
	if _, err := Preview(root, "/locked.txt", 1024); ErrorCode(err) != CodePermissionDenied {
		t.Fatalf("Preview locked file: got %q, want %q", ErrorCode(err), CodePermissionDenied)
	}
	var dst bytes.Buffer
	if _, err := Download(root, "/locked.txt", &dst, 1024); ErrorCode(err) != CodePermissionDenied {
		t.Fatalf("Download locked file: got %q, want %q", ErrorCode(err), CodePermissionDenied)
	}
}

func TestServeIdleExitsAfterTimeout(t *testing.T) {
	hb := filepath.Join(t.TempDir(), "hb")
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	start := time.Now()
	if err := ServeIdle(ctx, hb, 80*time.Millisecond, 20*time.Millisecond); err != nil {
		t.Fatalf("ServeIdle returned error: %v", err)
	}
	if elapsed := time.Since(start); elapsed < 60*time.Millisecond || elapsed > time.Second {
		t.Fatalf("unexpected idle exit duration: %v", elapsed)
	}
}
