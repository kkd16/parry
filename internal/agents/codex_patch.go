package agents

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode"
)

func codexPatchPaths(patch, workdir string) (paths, aliases []string, err error) {
	lines := strings.Split(strings.ReplaceAll(strings.TrimSpace(patch), "\r\n", "\n"), "\n")
	switch lines[0] {
	case "<<EOF", "<<'EOF'", `<<"EOF"`:
		if len(lines) >= 4 && strings.HasSuffix(lines[len(lines)-1], "EOF") {
			lines = lines[1 : len(lines)-1]
		}
	}
	if len(lines) < 2 || strings.TrimSpace(lines[0]) != "*** Begin Patch" ||
		strings.TrimSpace(lines[len(lines)-1]) != "*** End Patch" {
		return nil, nil, fmt.Errorf("invalid apply_patch boundaries")
	}

	inUpdate := false
	for _, line := range lines[1 : len(lines)-1] {
		if inUpdate {
			line = strings.TrimRightFunc(line, unicode.IsSpace)
		} else {
			line = strings.TrimSpace(line)
		}
		for _, header := range []string{"*** Add File: ", "*** Delete File: ", "*** Update File: ", "*** Move to: "} {
			path, ok := strings.CutPrefix(line, header)
			if !ok {
				continue
			}
			paths = append(paths, path)
			if alias := patchAlias(workdir, path, header == "*** Delete File: "); alias != "" {
				aliases = append(aliases, alias)
			}
			inUpdate = header == "*** Update File: " || header == "*** Move to: "
			break
		}
	}
	if len(paths) == 0 {
		return nil, nil, fmt.Errorf("apply_patch has no file paths")
	}
	return paths, aliases, nil
}

func patchAlias(workdir, path string, deleting bool) string {
	if !filepath.IsAbs(path) {
		path = filepath.Join(workdir, path)
		if !filepath.IsAbs(path) {
			return ""
		}
	}
	path = filepath.Clean(path)
	dir, file := path, ""
	if deleting {
		dir, file = filepath.Dir(path), filepath.Base(path)
	}
	const maxLinks = 40
	if resolved := filepath.Join(resolvePatchPath(dir, maxLinks), file); resolved != path {
		return resolved
	}
	return ""
}

func resolvePatchPath(path string, links int) string {
	resolved, err := filepath.EvalSymlinks(path)
	if err == nil {
		return resolved
	}
	parent := filepath.Dir(path)
	if !os.IsNotExist(err) || parent == path {
		return path
	}
	if target, err := os.Readlink(path); err == nil {
		if links == 0 {
			return path
		}
		if !filepath.IsAbs(target) {
			target = filepath.Join(parent, target)
		}
		return resolvePatchPath(target, links-1)
	}
	return filepath.Join(resolvePatchPath(parent, links), filepath.Base(path))
}
