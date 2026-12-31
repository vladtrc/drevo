package archive

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const ZipSizeLimit = 50_000_000

var zipExcludedPrefixes = []string{
	"context/",
	"site/",
	"bin/",
	"web/",
	"cmd/",
	"internal/",
	"docs/",
	".githooks/",
	".github/",
	".agents/",
	"AGENTS.md",
	"CLAUDE.md",
	"go.mod",
	"go.sum",
}

// ExportZip creates a portable ZIP archive of data files from Git HEAD (< 50 MB).
func ExportZip(root, outPath string) (string, int64, error) {
	if _, err := os.Stat(filepath.Join(root, ".git")); err != nil {
		return "", 0, fmt.Errorf("для экспорта нужен Git-репозиторий с коммитом HEAD")
	}
	cmd := exec.Command("git", "rev-parse", "--verify", "HEAD")
	cmd.Dir = root
	out, err := cmd.Output()
	if err != nil {
		return "", 0, fmt.Errorf("git rev-parse HEAD: %w", err)
	}
	commit := strings.TrimSpace(string(out))

	// List tracked files in HEAD
	lsCmd := exec.Command("git", "ls-tree", "-r", "--name-only", commit)
	lsCmd.Dir = root
	lsOut, err := lsCmd.Output()
	if err != nil {
		return "", 0, fmt.Errorf("git ls-tree: %w", err)
	}

	tmpPath := outPath + ".tmp"
	f, err := os.Create(tmpPath)
	if err != nil {
		return "", 0, err
	}
	zw := zip.NewWriter(f)
	_ = zw.SetComment(fmt.Sprintf("drevo handoff | git HEAD %s", commit))

	for _, rel := range strings.Split(strings.TrimSpace(string(lsOut)), "\n") {
		rel = strings.TrimSpace(rel)
		if rel == "" {
			continue
		}
		skip := false
		for _, ex := range zipExcludedPrefixes {
			if rel == ex || strings.HasPrefix(rel, ex) {
				skip = true
				break
			}
		}
		if skip {
			continue
		}

		showCmd := exec.Command("git", "show", commit+":"+rel)
		showCmd.Dir = root
		blob, err := showCmd.Output()
		if err != nil {
			_ = zw.Close()
			_ = f.Close()
			_ = os.Remove(tmpPath)
			return "", 0, fmt.Errorf("git show %s: %w", rel, err)
		}

		hdr := &zip.FileHeader{Name: rel, Method: zip.Deflate}
		switch strings.ToLower(filepath.Ext(rel)) {
		case ".jpg", ".jpeg", ".png", ".webp", ".gif":
			hdr.Method = zip.Store
		}
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			_ = zw.Close()
			_ = f.Close()
			_ = os.Remove(tmpPath)
			return "", 0, err
		}
		if _, err := io.Copy(w, bytes.NewReader(blob)); err != nil {
			_ = zw.Close()
			_ = f.Close()
			_ = os.Remove(tmpPath)
			return "", 0, err
		}
	}

	if err := zw.Close(); err != nil {
		_ = f.Close()
		_ = os.Remove(tmpPath)
		return "", 0, err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return "", 0, err
	}

	info, err := os.Stat(tmpPath)
	if err != nil {
		return "", 0, err
	}
	if info.Size() >= ZipSizeLimit {
		_ = os.Remove(tmpPath)
		return "", info.Size(), fmt.Errorf("архив превышает лимит 50 МБ (%d байт)", info.Size())
	}
	if err := os.Rename(tmpPath, outPath); err != nil {
		return "", 0, err
	}
	return commit, info.Size(), nil
}
