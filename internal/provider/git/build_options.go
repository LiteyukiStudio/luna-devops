package gitprovider

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
)

const gitBuildOptionsMaxDirectories = 80
const gitBuildOptionsMaxDepth = 3
const gitBuildOptionsConcurrency = 6

var buildTemplateDetectionFiles = map[string]bool{
	"Cargo.lock": true, "Cargo.toml": true, "Gemfile": true, "Gemfile.lock": true,
	"build.gradle": true, "build.gradle.kts": true, "bun.lock": true, "bun.lockb": true,
	"go.mod": true, "gradlew": true, "index.html": true, "package.json": true,
	"next.config.js": true, "next.config.mjs": true, "next.config.ts": true,
	"pnpm-lock.yaml": true, "pom.xml": true, "pyproject.toml": true, "uv.lock": true,
	"vite.config.js": true, "vite.config.ts": true, "yarn.lock": true,
}

func (c Client) DiscoverBuildOptions(ctx context.Context, owner, repo, ref string) (BuildOptions, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		ref = "main"
	}
	options, err := c.discoverBuildOptionsByTree(ctx, owner, repo, ref)
	if err == nil && !options.Truncated {
		c.populateDockerfileExposedPorts(ctx, owner, repo, ref, &options)
		return options, nil
	}
	fallbackOptions, fallbackErr := c.discoverBuildOptionsByContents(ctx, owner, repo, ref)
	if fallbackErr != nil {
		if err != nil {
			return BuildOptions{}, err
		}
		return BuildOptions{}, fallbackErr
	}
	if err == nil && options.Truncated {
		fallbackOptions.Truncated = true
	}
	c.populateDockerfileExposedPorts(ctx, owner, repo, ref, &fallbackOptions)
	return fallbackOptions, nil
}

func (c Client) populateDockerfileExposedPorts(ctx context.Context, owner, repo, ref string, options *BuildOptions) {
	if options == nil || len(options.Dockerfiles) == 0 {
		return
	}
	exposedPorts := make(map[string][]int)
	var lock sync.Mutex
	guard := make(chan struct{}, gitBuildOptionsConcurrency)
	var wg sync.WaitGroup
	for _, dockerfile := range options.Dockerfiles {
		dockerfile := dockerfile
		wg.Add(1)
		go func() {
			defer wg.Done()
			select {
			case guard <- struct{}{}:
				defer func() { <-guard }()
			case <-ctx.Done():
				return
			}
			content, err := c.ReadFile(ctx, owner, repo, dockerfile, ref)
			if err != nil {
				return
			}
			ports := parseDockerfileExposedPorts(content.Content)
			if len(ports) > 0 {
				lock.Lock()
				exposedPorts[dockerfile] = ports
				lock.Unlock()
			}
		}()
	}
	wg.Wait()
	if len(exposedPorts) > 0 {
		options.ExposedPorts = exposedPorts
	}
}

func (c Client) discoverBuildOptionsByTree(ctx context.Context, owner, repo, ref string) (BuildOptions, error) {
	branch, err := c.GetBranch(ctx, owner, repo, ref)
	if err != nil {
		return BuildOptions{}, err
	}
	params := map[string]string{}
	switch c.provider.Type {
	case "github":
		params["recursive"] = "1"
	case "gitea":
		params["recursive"] = "true"
	default:
		return BuildOptions{}, fmt.Errorf("git provider type %q is not supported", c.provider.Type)
	}
	var tree gitTreeResponse
	if err := c.getJSON(ctx, c.apiURL(fmt.Sprintf("/repos/%s/%s/git/trees/%s", pathEscape(owner), pathEscape(repo), pathEscape(branch.SHA)), params), &tree); err != nil {
		return BuildOptions{}, err
	}
	dockerfiles := map[string]struct{}{}
	detectedFiles := map[string]struct{}{}
	directories := map[string]struct{}{".": {}}
	for _, item := range tree.Tree {
		path := strings.Trim(strings.TrimSpace(item.Path), "/")
		if path == "" {
			continue
		}
		switch normalizeContentType(item.Type) {
		case "dir":
			directories[path] = struct{}{}
		case "file":
			parts := strings.Split(path, "/")
			name := parts[len(parts)-1]
			if isDockerfileName(name) {
				dockerfiles[path] = struct{}{}
			}
			if isBuildTemplateDetectionFile(name) {
				detectedFiles[path] = struct{}{}
			}
		}
	}
	return BuildOptions{
		Directories:   sortedPathSet(directories),
		Dockerfiles:   sortedPathSet(dockerfiles),
		DetectedFiles: sortedPathSet(detectedFiles),
		Strategy:      "recursive-tree",
		Truncated:     tree.Truncated,
	}, nil
}

func (c Client) discoverBuildOptionsByContents(ctx context.Context, owner, repo, ref string) (BuildOptions, error) {
	dockerfiles := map[string]struct{}{}
	detectedFiles := map[string]struct{}{}
	directories := map[string]struct{}{".": {}}

	type dirEntry struct {
		path  string
		depth int
	}
	level := []dirEntry{{path: "", depth: 0}}
	scanned := 0
	truncated := false

	for len(level) > 0 && scanned < gitBuildOptionsMaxDirectories {
		remaining := gitBuildOptionsMaxDirectories - scanned
		batch := level
		if len(batch) > remaining {
			batch = batch[:remaining]
			truncated = true
		}
		scanned += len(batch)

		results := make([][]ContentItem, len(batch))
		var firstErr error
		var errOnce sync.Once
		batchCtx, cancel := context.WithCancel(ctx)
		guard := make(chan struct{}, gitBuildOptionsConcurrency)
		var wg sync.WaitGroup
		for index, current := range batch {
			index := index
			current := current
			wg.Add(1)
			go func() {
				defer wg.Done()
				select {
				case guard <- struct{}{}:
					defer func() { <-guard }()
				case <-batchCtx.Done():
					return
				}
				items, err := c.ListContents(batchCtx, owner, repo, current.path, ref)
				if err != nil {
					errOnce.Do(func() {
						firstErr = err
						cancel()
					})
					return
				}
				results[index] = items
			}()
		}
		wg.Wait()
		cancel()
		if firstErr != nil {
			return BuildOptions{}, firstErr
		}
		if err := ctx.Err(); err != nil {
			return BuildOptions{}, err
		}

		nextLevel := make([]dirEntry, 0)
		for index, current := range batch {
			for _, item := range results[index] {
				switch item.Type {
				case "dir":
					directories[item.Path] = struct{}{}
					if current.depth < gitBuildOptionsMaxDepth {
						nextLevel = append(nextLevel, dirEntry{path: item.Path, depth: current.depth + 1})
					}
				case "file":
					if isDockerfileName(item.Name) {
						dockerfiles[item.Path] = struct{}{}
					}
					if isBuildTemplateDetectionFile(item.Name) {
						detectedFiles[item.Path] = struct{}{}
					}
				}
			}
		}
		if len(nextLevel) > 0 && scanned >= gitBuildOptionsMaxDirectories {
			truncated = true
		}
		level = nextLevel
	}
	return BuildOptions{
		Directories:   sortedPathSet(directories),
		Dockerfiles:   sortedPathSet(dockerfiles),
		DetectedFiles: sortedPathSet(detectedFiles),
		Strategy:      "contents-bfs",
		Truncated:     truncated,
	}, nil
}

func isDockerfileName(name string) bool {
	return name == "Dockerfile" || strings.HasPrefix(name, "Dockerfile.") || strings.HasSuffix(name, ".Dockerfile")
}

func isBuildTemplateDetectionFile(name string) bool {
	return buildTemplateDetectionFiles[name] || strings.HasSuffix(strings.ToLower(name), ".csproj")
}

func parseDockerfileExposedPorts(content string) []int {
	seen := map[int]bool{}
	ports := []int{}
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 || !strings.EqualFold(fields[0], "EXPOSE") {
			continue
		}
		for _, field := range fields[1:] {
			value := strings.TrimSpace(strings.SplitN(field, "/", 2)[0])
			port, err := strconv.Atoi(value)
			if err != nil || port < 1 || port > 65535 || seen[port] {
				continue
			}
			seen[port] = true
			ports = append(ports, port)
		}
	}
	return ports
}

func sortedPathSet(paths map[string]struct{}) []string {
	output := make([]string, 0, len(paths))
	for path := range paths {
		output = append(output, path)
	}
	sortBuildPaths(output)
	return output
}

func sortBuildPaths(paths []string) {
	sort.Slice(paths, func(i, j int) bool {
		if paths[i] == "." {
			return true
		}
		if paths[j] == "." {
			return false
		}
		return paths[i] < paths[j]
	})
}
