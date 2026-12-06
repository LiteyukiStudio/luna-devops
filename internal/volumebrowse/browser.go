package volumebrowse

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"os"
	"path"
	"sort"
	"strings"
	"unicode/utf8"
)

// NormalizePath validates and canonicalizes a volume-relative POSIX path.
// It returns (displayPath, relPath, err) where displayPath starts with "/" and
// relPath is suitable for os.Root operations ("." for volume root).
func NormalizePath(raw string) (string, string, error) {
	if len(raw) > MaxPathLength {
		return "", "", newError(CodePathInvalid, "path exceeds maximum length", nil)
	}
	if strings.ContainsAny(raw, "\x00\r\n") {
		return "", "", newError(CodePathInvalid, "path contains invalid control characters", nil)
	}
	if raw == "" || raw == "/" {
		return "/", ".", nil
	}
	parts := strings.Split(raw, "/")
	segments := make([]string, 0, len(parts))
	for _, segment := range parts {
		if segment == "" {
			continue
		}
		if segment == "." || segment == ".." {
			return "", "", newError(CodePathInvalid, "relative dot segments are not allowed", nil)
		}
		segments = append(segments, segment)
	}
	if len(segments) == 0 {
		return "/", ".", nil
	}
	rel := strings.Join(segments, "/")
	return "/" + rel, rel, nil
}

// Browse lists a single directory inside rootDir without following symlinks.
func Browse(rootDir, rawPath string, limit int) (BrowseResult, error) {
	if limit <= 0 {
		limit = DefaultBrowseLimit
	}
	if limit > MaxBrowseLimit {
		limit = MaxBrowseLimit
	}
	displayPath, relPath, err := NormalizePath(rawPath)
	if err != nil {
		return BrowseResult{}, err
	}
	root, err := os.OpenRoot(rootDir)
	if err != nil {
		return BrowseResult{}, mapOSError(err)
	}
	defer func() { _ = root.Close() }()

	info, err := ensureNoSymlinkPath(root, relPath)
	if err != nil {
		return BrowseResult{}, err
	}
	if !info.IsDir() {
		return BrowseResult{}, newError(CodeNotDirectory, "target path is not a directory", nil)
	}

	dirFile, err := root.Open(relPath)
	if err != nil {
		return BrowseResult{}, mapOSError(err)
	}
	defer func() { _ = dirFile.Close() }()

	stat, err := dirFile.Stat()
	if err != nil {
		return BrowseResult{}, mapOSError(err)
	}
	if !stat.IsDir() {
		return BrowseResult{}, newError(CodeNotDirectory, "target path is not a directory", nil)
	}

	var dirEntries []fs.DirEntry
	scanTruncated := false
	for len(dirEntries) <= MaxScanEntries {
		batchSize := 1024
		remaining := MaxScanEntries + 1 - len(dirEntries)
		if remaining < batchSize {
			batchSize = remaining
		}
		batch, readErr := dirFile.ReadDir(batchSize)
		if len(batch) > 0 {
			dirEntries = append(dirEntries, batch...)
		}
		if errors.Is(readErr, io.EOF) {
			break
		}
		if readErr != nil {
			return BrowseResult{}, mapOSError(readErr)
		}
		if len(batch) == 0 {
			break
		}
	}
	if len(dirEntries) > MaxScanEntries {
		scanTruncated = true
		dirEntries = dirEntries[:MaxScanEntries]
	}

	entries := make([]Entry, 0, len(dirEntries))
	for _, item := range dirEntries {
		entryInfo, infoErr := item.Info()
		if infoErr != nil {
			if errors.Is(infoErr, os.ErrNotExist) {
				continue
			}
			continue
		}
		name := item.Name()
		entryDisplay := "/" + name
		entryRel := name
		if displayPath != "/" {
			entryDisplay = displayPath + "/" + name
			entryRel = relPath + "/" + name
		}
		mode := entryInfo.Mode()
		entry := Entry{
			Name:     name,
			Path:     entryDisplay,
			ModTime:  entryInfo.ModTime().UTC(),
			Mode:     mode.String(),
			Readable: isEntryReadable(entryInfo),
		}
		switch {
		case mode&os.ModeSymlink != 0:
			entry.Type = EntryTypeSymlink
			if target, linkErr := root.Readlink(entryRel); linkErr == nil {
				if len(target) > MaxSymlinkTargetLength {
					target = target[:MaxSymlinkTargetLength]
				}
				entry.SymlinkTarget = target
			}
		case mode.IsDir():
			entry.Type = EntryTypeDir
		case mode.IsRegular():
			entry.Type = EntryTypeFile
			entry.SizeBytes = entryInfo.Size()
		default:
			entry.Type = EntryTypeOther
		}
		entries = append(entries, entry)
	}

	sort.Slice(entries, func(i, j int) bool {
		iDir := entries[i].Type == EntryTypeDir
		jDir := entries[j].Type == EntryTypeDir
		if iDir != jDir {
			return iDir
		}
		iLower := strings.ToLower(entries[i].Name)
		jLower := strings.ToLower(entries[j].Name)
		if iLower != jLower {
			return iLower < jLower
		}
		return entries[i].Name < entries[j].Name
	})

	truncated := scanTruncated
	if len(entries) > limit {
		truncated = true
		entries = entries[:limit]
	}
	entries, budgetTruncated := enforceBrowseResponseBudget(displayPath, entries, MaxBrowseResponseBytes)
	if budgetTruncated {
		truncated = true
	}
	return BrowseResult{
		Path:          displayPath,
		Entries:       entries,
		TotalReturned: len(entries),
		Truncated:     truncated,
	}, nil
}

func enforceBrowseResponseBudget(displayPath string, entries []Entry, maxBytes int) ([]Entry, bool) {
	if maxBytes <= 0 || len(entries) == 0 {
		return entries, false
	}
	// Reserve overhead for ControlRecord wrapper, path, and metadata fields.
	used := len(ControlRecordPrefix) + len(displayPath) + 256
	kept := make([]Entry, 0, len(entries))
	for _, entry := range entries {
		encoded, err := json.Marshal(entry)
		if err != nil {
			continue
		}
		needed := len(encoded) + 1
		if len(kept) > 0 && used+needed > maxBytes {
			return kept, true
		}
		used += needed
		kept = append(kept, entry)
	}
	return kept, false
}

// Preview reads a bounded UTF-8 text preview of a regular file inside rootDir.
func Preview(rootDir, rawPath string, maxBytes int64) (PreviewResult, error) {
	if maxBytes <= 0 {
		maxBytes = DefaultPreviewMaxBytes
	}
	if maxBytes > MaxPreviewBytes {
		maxBytes = MaxPreviewBytes
	}
	displayPath, relPath, err := NormalizePath(rawPath)
	if err != nil {
		return PreviewResult{}, err
	}
	if relPath == "." {
		return PreviewResult{}, newError(CodeIsDirectory, "cannot preview a directory", nil)
	}
	root, err := os.OpenRoot(rootDir)
	if err != nil {
		return PreviewResult{}, mapOSError(err)
	}
	defer func() { _ = root.Close() }()

	info, err := ensureNoSymlinkPath(root, relPath)
	if err != nil {
		return PreviewResult{}, err
	}
	if info.IsDir() {
		return PreviewResult{}, newError(CodeIsDirectory, "cannot preview a directory", nil)
	}
	if !info.Mode().IsRegular() {
		return PreviewResult{}, newError(CodeUnsupportedFileType, "only regular files can be previewed", nil)
	}

	file, err := root.Open(relPath)
	if err != nil {
		return PreviewResult{}, mapOSError(err)
	}
	defer func() { _ = file.Close() }()

	stat, err := file.Stat()
	if err != nil {
		return PreviewResult{}, mapOSError(err)
	}
	if stat.IsDir() {
		return PreviewResult{}, newError(CodeIsDirectory, "cannot preview a directory", nil)
	}
	if !stat.Mode().IsRegular() {
		return PreviewResult{}, newError(CodeUnsupportedFileType, "only regular files can be previewed", nil)
	}

	raw, err := io.ReadAll(io.LimitReader(file, maxBytes+1))
	if err != nil {
		return PreviewResult{}, mapOSError(err)
	}
	truncated := int64(len(raw)) > maxBytes
	if truncated {
		raw = raw[:maxBytes]
	}

	name := path.Base(displayPath)
	isBinary := bytes.IndexByte(raw, 0) >= 0
	if !isBinary {
		candidate := raw
		if truncated {
			candidate = trimIncompleteUTF8Suffix(candidate)
		}
		if !utf8.Valid(candidate) {
			isBinary = true
		} else {
			raw = candidate
		}
	}

	result := PreviewResult{
		Path:      displayPath,
		Name:      name,
		SizeBytes: stat.Size(),
		Truncated: truncated,
		IsBinary:  isBinary,
	}
	if isBinary {
		result.ContentType = detectBinaryContentType(raw)
		return result, nil
	}
	result.ContentType = detectTextContentType(name, raw)
	result.Content = string(raw)
	return result, nil
}

// Download streams a regular file inside rootDir to dst without following symlinks.
func Download(rootDir, rawPath string, dst io.Writer, maxBytes int64) (DownloadResult, error) {
	if dst == nil {
		return DownloadResult{}, newError(CodeFailed, "download destination is required", nil)
	}
	if maxBytes <= 0 {
		maxBytes = DefaultDownloadMaxBytes
	}
	displayPath, relPath, err := NormalizePath(rawPath)
	if err != nil {
		return DownloadResult{}, err
	}
	if relPath == "." {
		return DownloadResult{}, newError(CodeIsDirectory, "cannot download a directory", nil)
	}
	root, err := os.OpenRoot(rootDir)
	if err != nil {
		return DownloadResult{}, mapOSError(err)
	}
	defer func() { _ = root.Close() }()

	info, err := ensureNoSymlinkPath(root, relPath)
	if err != nil {
		return DownloadResult{}, err
	}
	if info.IsDir() {
		return DownloadResult{}, newError(CodeIsDirectory, "cannot download a directory", nil)
	}
	if !info.Mode().IsRegular() {
		return DownloadResult{}, newError(CodeUnsupportedFileType, "only regular files can be downloaded", nil)
	}

	file, err := root.Open(relPath)
	if err != nil {
		return DownloadResult{}, mapOSError(err)
	}
	defer func() { _ = file.Close() }()

	stat, err := file.Stat()
	if err != nil {
		return DownloadResult{}, mapOSError(err)
	}
	if stat.IsDir() {
		return DownloadResult{}, newError(CodeIsDirectory, "cannot download a directory", nil)
	}
	if !stat.Mode().IsRegular() {
		return DownloadResult{}, newError(CodeUnsupportedFileType, "only regular files can be downloaded", nil)
	}
	if stat.Size() > maxBytes {
		return DownloadResult{}, newError(CodeFileTooLarge, "file exceeds maximum download size", nil)
	}

	headerBuf := make([]byte, 512)
	n, readErr := file.Read(headerBuf)
	if readErr != nil && !errors.Is(readErr, io.EOF) {
		return DownloadResult{}, mapOSError(readErr)
	}
	header := headerBuf[:n]
	name := path.Base(displayPath)
	contentType := detectDownloadContentType(name, header)

	var written int64
	if len(header) > 0 {
		if int64(len(header)) > maxBytes {
			return DownloadResult{}, newError(CodeFileTooLarge, "file exceeds maximum download size", nil)
		}
		nw, writeErr := dst.Write(header)
		written += int64(nw)
		if writeErr != nil {
			return DownloadResult{}, newError(CodeFailed, "failed to stream download", writeErr)
		}
	}
	if !errors.Is(readErr, io.EOF) {
		remainingLimit := maxBytes - written + 1
		copied, copyErr := io.Copy(dst, io.LimitReader(file, remainingLimit))
		written += copied
		if copyErr != nil {
			return DownloadResult{}, newError(CodeFailed, "failed to stream download", copyErr)
		}
		if written > maxBytes {
			return DownloadResult{}, newError(CodeFileTooLarge, "file exceeds maximum download size", nil)
		}
	}
	return DownloadResult{
		Path:        displayPath,
		Name:        name,
		SizeBytes:   written,
		ContentType: contentType,
	}, nil
}

func ensureNoSymlinkPath(root *os.Root, relPath string) (fs.FileInfo, error) {
	if relPath == "." {
		info, err := root.Lstat(".")
		if err != nil {
			return nil, mapOSError(err)
		}
		return info, nil
	}
	segments := strings.Split(relPath, "/")
	current := ""
	var info fs.FileInfo
	for index, segment := range segments {
		if current == "" {
			current = segment
		} else {
			current += "/" + segment
		}
		var err error
		info, err = root.Lstat(current)
		if err != nil {
			return nil, mapOSError(err)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return nil, newError(CodeSymlinkUnsupported, "symlinks cannot be traversed or read", nil)
		}
		if index < len(segments)-1 && !info.IsDir() {
			return nil, newError(CodeNotDirectory, "parent path is not a directory", nil)
		}
	}
	return info, nil
}

// trimIncompleteUTF8Suffix removes up to 3 trailing bytes belonging to a truncated
// multi-byte UTF-8 sequence when a file was capped at maxBytes.
func trimIncompleteUTF8Suffix(data []byte) []byte {
	for trimmed := 0; trimmed < 3 && len(data) > 0; trimmed++ {
		if utf8.Valid(data) {
			return data
		}
		r, size := utf8.DecodeLastRune(data)
		if r != utf8.RuneError || size != 1 {
			break
		}
		data = data[:len(data)-1]
	}
	return data
}

func detectTextContentType(name string, content []byte) string {
	ext := strings.ToLower(path.Ext(name))
	switch ext {
	case ".json":
		return "application/json; charset=utf-8"
	case ".yaml", ".yml":
		return "text/yaml; charset=utf-8"
	case ".toml":
		return "application/toml; charset=utf-8"
	case ".xml":
		return "application/xml; charset=utf-8"
	case ".md", ".markdown":
		return "text/markdown; charset=utf-8"
	case ".log", ".txt", ".conf", ".ini", ".env", ".properties":
		return "text/plain; charset=utf-8"
	}
	if ext != "" {
		if byExt := mime.TypeByExtension(ext); byExt != "" && (strings.HasPrefix(byExt, "text/") || strings.Contains(byExt, "json") || strings.Contains(byExt, "xml") || strings.Contains(byExt, "javascript")) {
			return byExt
		}
	}
	if len(content) == 0 {
		return "text/plain; charset=utf-8"
	}
	detected := http.DetectContentType(content)
	if strings.HasPrefix(detected, "text/") {
		return detected
	}
	return "text/plain; charset=utf-8"
}

func detectBinaryContentType(content []byte) string {
	if len(content) == 0 {
		return "application/octet-stream"
	}
	return http.DetectContentType(content)
}

func detectDownloadContentType(name string, header []byte) string {
	if ext := strings.ToLower(path.Ext(name)); ext != "" {
		if byExt := mime.TypeByExtension(ext); byExt != "" {
			return byExt
		}
	}
	if len(header) == 0 {
		return "application/octet-stream"
	}
	return http.DetectContentType(header)
}
