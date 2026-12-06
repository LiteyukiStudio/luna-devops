package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/LiteyukiStudio/devops/internal/volumebrowse"
)

func TestVolumeTransferBrowsePreviewDownloadCommands(t *testing.T) {
	root := t.TempDir()
	hb := filepath.Join(t.TempDir(), ".hb")
	if err := os.WriteFile(filepath.Join(root, "-dash.txt"), []byte("hello world"), 0o644); err != nil {
		t.Fatal(err)
	}

	// browse
	var browseOut bytes.Buffer
	code := runBrowse([]string{
		"--data-path=" + root,
		"--path=/",
		"--limit=10",
		"--heartbeat-path=" + hb,
	}, &browseOut)
	if code != 0 {
		t.Fatalf("runBrowse exited %d, out=%s", code, browseOut.String())
	}
	record := parseTestBrowseRecord(t, browseOut.String())
	if record.Browse == nil || len(record.Browse.Entries) != 1 || record.Browse.Entries[0].Name != "-dash.txt" {
		t.Fatalf("unexpected browse record: %+v", record)
	}
	if _, err := os.Stat(hb); err != nil {
		t.Fatalf("expected heartbeat file created: %v", err)
	}

	// preview leading-dash filename using --path=<value>
	var previewOut bytes.Buffer
	code = runPreview([]string{
		"--data-path=" + root,
		"--path=/-dash.txt",
		"--max-bytes=64",
		"--heartbeat-path=" + hb,
	}, &previewOut)
	if code != 0 {
		t.Fatalf("runPreview exited %d, out=%s", code, previewOut.String())
	}
	previewRec := parseTestBrowseRecord(t, previewOut.String())
	if previewRec.Preview == nil || previewRec.Preview.Content != "hello world" {
		t.Fatalf("unexpected preview record: %+v", previewRec)
	}

	// download
	var dlStdout, dlStderr bytes.Buffer
	code = runDownload([]string{
		"--data-path=" + root,
		"--path=/-dash.txt",
		"--max-bytes=1024",
		"--heartbeat-path=" + hb,
	}, &dlStdout, &dlStderr)
	if code != 0 {
		t.Fatalf("runDownload exited %d, stderr=%s", code, dlStderr.String())
	}
	if dlStdout.String() != "hello world" {
		t.Fatalf("download stdout = %q, want %q", dlStdout.String(), "hello world")
	}
	dlRec := parseTestBrowseRecord(t, dlStderr.String())
	if dlRec.Download == nil || dlRec.Download.SizeBytes != 11 {
		t.Fatalf("unexpected download record: %+v", dlRec)
	}

	// traversal error
	var errOut bytes.Buffer
	code = runBrowse([]string{
		"--data-path=" + root,
		"--path=/../etc",
	}, &errOut)
	if code == 0 {
		t.Fatal("expected traversal browse to fail")
	}
	errRec := parseTestBrowseRecord(t, errOut.String())
	if errRec.ErrorCode != volumebrowse.CodePathInvalid {
		t.Fatalf("got errorCode %q, want %q", errRec.ErrorCode, volumebrowse.CodePathInvalid)
	}
}

func parseTestBrowseRecord(t *testing.T, output string) volumebrowse.ControlRecord {
	t.Helper()
	line := strings.TrimSpace(output)
	if !strings.HasPrefix(line, volumebrowse.ControlRecordPrefix) {
		t.Fatalf("missing control prefix in %q", output)
	}
	var rec volumebrowse.ControlRecord
	if err := json.Unmarshal([]byte(strings.TrimPrefix(line, volumebrowse.ControlRecordPrefix)), &rec); err != nil {
		t.Fatalf("unmarshal record failed: %v", err)
	}
	return rec
}
