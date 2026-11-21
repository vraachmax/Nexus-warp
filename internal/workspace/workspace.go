// Package workspace builds a deliberately limited, local-only coding workspace.
// It is NOT a sandbox by itself: isolation requires running the resulting
// workspace in an OS-enforced container or VM.
package workspace

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const (
	maxFileSize  int64 = 32 << 20
	maxTotalSize int64 = 512 << 20
)

type Manifest struct {
	Version int               `json:"version"`
	Source  string            `json:"source"`
	Files   map[string]string `json:"files"`
	Skipped []string          `json:"skipped"`
	Bytes   int64             `json:"bytes"`
	Warning string            `json:"warning"`
}

type Change struct {
	Path string `json:"path"`
	Kind string `json:"kind"`
}

func forbiddenName(name string, dir bool) bool {
	n := strings.ToLower(name)
	if dir {
		switch n {
		case ".git", ".ssh", ".aws", ".kube", ".gnupg", ".config", ".local", ".claude", ".cursor", "node_modules", ".venv", "venv", "__pycache__", ".next", "dist", "build", ".terraform", ".idea", ".vscode", ".npm":
			return true
		}
	}
	switch {
	case n == ".env" || strings.HasPrefix(n, ".env.") || n == ".mcp.json" || n == ".gitconfig" || n == ".npmrc" || n == ".pypirc" || n == ".netrc" || n == "credentials" || n == "credentials.json" || n == "secrets.json" || n == "id_rsa" || n == "id_ed25519", strings.HasSuffix(n, ".pem"), strings.HasSuffix(n, ".key"), strings.HasSuffix(n, ".p12"), strings.HasSuffix(n, ".pfx"), strings.HasSuffix(n, ".tfstate"), strings.HasSuffix(n, ".tfstate.backup"), strings.HasSuffix(n, ".keystore"), strings.HasSuffix(n, ".kdbx"), strings.Contains(n, "service-account"), strings.Contains(n, "service_account"), strings.Contains(n, "private_key"):
		return true
	}
	return false
}

func ValidateBundle(bundle string) (string, string, error) {
	root, err := filepath.Abs(bundle)
	if err != nil {
		return "", "", err
	}
	project := filepath.Join(root, "project")
	home := filepath.Join(root, "private-home")
	for _, p := range []string{root, project, home} {
		st, e := os.Lstat(p)
		if e != nil {
			return "", "", e
		}
		if !st.IsDir() || st.Mode()&os.ModeSymlink != 0 {
			return "", "", fmt.Errorf("небезопасная директория: %s", p)
		}
	}
	b, e := os.ReadFile(filepath.Join(root, "manifest.json"))
	if e != nil {
		return "", "", e
	}
	var m Manifest
	if e = json.Unmarshal(b, &m); e != nil || m.Version != 1 {
		return "", "", errors.New("неверный manifest.json")
	}
	return project, home, nil
}

func Prepare(source, output string) (Manifest, error) {
	result := Manifest{Version: 1, Files: map[string]string{}, Warning: "Содержимое разрешённых исходников может раскрывать регион или секреты. Ручная проверка обязательна; сеть и аккаунт не защищены этой копией."}
	src, err := filepath.EvalSymlinks(source)
	if err != nil {
		return result, err
	}
	src, err = filepath.Abs(src)
	if err != nil {
		return result, err
	}
	st, err := os.Stat(src)
	if err != nil {
		return result, err
	}
	if !st.IsDir() {
		return result, errors.New("исходник должен быть каталогом")
	}
	home, _ := os.UserHomeDir()
	home, _ = filepath.EvalSymlinks(home)
	if src == "/" || src == home || src == "/home" || src == "/Users" || src == "/etc" || src == "/var" || src == "/root" {
		return result, errors.New("нельзя копировать всю домашнюю или системную папку")
	}
	dest, err := filepath.Abs(output)
	if err != nil {
		return result, err
	}
	inSrc, _ := filepath.Rel(src, dest)
	inDst, _ := filepath.Rel(dest, src)
	if inSrc == "." || (inSrc != ".." && !strings.HasPrefix(inSrc, ".."+string(filepath.Separator))) || inDst == "." || (inDst != ".." && !strings.HasPrefix(inDst, ".."+string(filepath.Separator))) {
		return result, errors.New("исходник и изолированная копия не могут быть вложены друг в друга")
	}
	if err = os.Mkdir(dest, 0700); err != nil {
		return result, fmt.Errorf("создайте новый, несуществующий путь для копии: %w", err)
	}
	defer func() {
		if err != nil {
			os.RemoveAll(dest)
		}
	}()
	for _, d := range []string{"project", "private-home"} {
		if e := os.Mkdir(filepath.Join(dest, d), 0700); e != nil {
			err = e
			return result, err
		}
	}
	result.Source = src
	e := filepath.WalkDir(src, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, e := filepath.Rel(src, path)
		if e != nil {
			return e
		}
		if rel == "." {
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			result.Skipped = append(result.Skipped, rel+" (symlink)")
			return nil
		}
		if forbiddenName(d.Name(), d.IsDir()) {
			result.Skipped = append(result.Skipped, rel+" (sensitive/build)")
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.IsDir() && !d.Type().IsRegular() {
			result.Skipped = append(result.Skipped, rel+" (special)")
			return nil
		}
		target := filepath.Join(dest, "project", rel)
		if d.IsDir() {
			return os.Mkdir(target, 0700)
		}
		info, e := d.Info()
		if e != nil {
			return e
		}
		if info.Size() > maxFileSize {
			result.Skipped = append(result.Skipped, rel+" (large)")
			return nil
		}
		if result.Bytes+info.Size() > maxTotalSize {
			return fmt.Errorf("лимит размера копии %d MiB превышен", maxTotalSize>>20)
		}
		in, e := os.Open(path)
		if e != nil {
			return e
		}
		defer in.Close()
		// O_EXCL: never write through preexisting paths inside the new bundle.
		mode := os.FileMode(0600)
		if info.Mode()&0111 != 0 {
			mode = 0700
		}
		out, e := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
		if e != nil {
			return e
		}
		hash := sha256.New()
		n, e := io.Copy(io.MultiWriter(out, hash), io.LimitReader(in, maxFileSize+1))
		ce := out.Close()
		if e != nil {
			return e
		}
		if ce != nil {
			return ce
		}
		if n > maxFileSize {
			return fmt.Errorf("файл вырос во время копирования: %s", rel)
		}
		result.Files[filepath.ToSlash(rel)] = hex.EncodeToString(hash.Sum(nil))
		result.Bytes += n
		return nil
	})
	if e != nil {
		err = e
		return result, err
	}
	sort.Strings(result.Skipped)
	data, e := json.MarshalIndent(result, "", "  ")
	if e != nil {
		err = e
		return result, err
	}
	if e = os.WriteFile(filepath.Join(dest, "manifest.json"), data, 0600); e != nil {
		err = e
		return result, err
	}
	return result, nil
}

func Changes(bundle string) ([]Change, error) {
	project, _, err := ValidateBundle(bundle)
	if err != nil {
		return nil, err
	}
	b, err := os.ReadFile(filepath.Join(bundle, "manifest.json"))
	if err != nil {
		return nil, err
	}
	var m Manifest
	if err = json.Unmarshal(b, &m); err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	changes := []Change{}
	err = filepath.WalkDir(project, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, e := filepath.Rel(project, path)
		if e != nil {
			return e
		}
		if rel == "." {
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			changes = append(changes, Change{filepath.ToSlash(rel), "symlink-requires-review"})
			return nil
		}
		if d.IsDir() {
			return nil
		}
		if !d.Type().IsRegular() {
			changes = append(changes, Change{filepath.ToSlash(rel), "special-requires-review"})
			return nil
		}
		rel = filepath.ToSlash(rel)
		seen[rel] = true
		f, e := os.Open(path)
		if e != nil {
			return e
		}
		h := sha256.New()
		_, e = io.Copy(h, f)
		f.Close()
		if e != nil {
			return e
		}
		hash := hex.EncodeToString(h.Sum(nil))
		prev, ok := m.Files[rel]
		if !ok {
			changes = append(changes, Change{rel, "added"})
		} else if prev != hash {
			changes = append(changes, Change{rel, "modified"})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	for p := range m.Files {
		if !seen[p] {
			changes = append(changes, Change{p, "deleted"})
		}
	}
	sort.Slice(changes, func(i, j int) bool { return changes[i].Path < changes[j].Path })
	return changes, nil
}
