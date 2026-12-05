package main

import (
	"bufio"
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"go/format"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

const (
	brandFile   = "brand.env"
	appliedFile = ".brand.applied"
	genFile     = "internal/brand/zz_generated.go"
)

var required = []string{"NAME", "DISPLAY_NAME", "CLI_NAME", "DOMAIN", "API_GROUP", "GITHUB_ORG", "MODULE"}

var slugRE = regexp.MustCompile("^[a-z][a-z0-9-]*$")

type pair struct {
	from, to string
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "rebrand:", err)
		os.Exit(1)
	}
}

func run() error {
	next, err := load(brandFile)
	if err != nil {
		return err
	}

	if err := validate(next); err != nil {
		return err
	}

	prev, err := load(appliedFile)
	if errors.Is(err, os.ErrNotExist) {
		prev = next
	} else if err != nil {
		return err
	}

	pairs := replacements(prev, next)
	changed, renamed := 0, 0
	if len(pairs) > 0 {
		files, err := repoFiles()
		if err != nil {
			return err
		}
		for _, f := range files {
			ok, err := rewrite(f, pairs)
			if err != nil {
				return fmt.Errorf("%s: %w", f, err)
			}
			if ok {
				changed++
			}
			moved, err := rename(f, pairs)
			if err != nil {
				return fmt.Errorf("%s: %w", f, err)
			}
			if moved {
				renamed++
			}
		}
	}

	if err := generate(next); err != nil {
		return err
	}

	if err := copyFile(brandFile, appliedFile); err != nil {
		return err
	}

	fmt.Printf("rebrand: %d name changes, %d files rewritten, %d paths renamed\n", len(pairs), changed, renamed)
	return nil
}

func load(path string) (map[string]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()

	vals := map[string]string{}
	sc := bufio.NewScanner(f)
	for line := 1; sc.Scan(); line++ {
		text := strings.TrimSpace(sc.Text())
		if text == "" || strings.HasPrefix(text, "#") {
			continue
		}
		key, value, ok := strings.Cut(text, "=")
		if !ok {
			return nil, fmt.Errorf("%s:%d: expected KEY=VALUE", path, line)
		}
		vals[strings.TrimSpace(key)] = strings.TrimSpace(value)
	}
	return vals, sc.Err()
}

func validate(b map[string]string) error {
	for _, k := range required {
		if b[k] == "" {
			return fmt.Errorf("%s: %s is missing or empty", brandFile, k)
		}
	}
	for _, k := range []string{"NAME", "CLI_NAME", "API_GROUP"} {
		if !slugRE.MatchString(b[k]) {
			return fmt.Errorf("%s: %s=%q must be lowercase letters and digits, starting with a letter", brandFile, k, b[k])
		}
	}
	if !strings.HasSuffix(b["MODULE"], "/"+b["NAME"]) {
		fmt.Fprintf(os.Stderr, "rebrand: warning: MODULE %q does not end in /%s\n", b["MODULE"], b["NAME"])
	}
	return nil
}

func replacements(prev, next map[string]string) []pair {
	candidates := []pair{
		{prev["MODULE"], next["MODULE"]},
		{prev["API_GROUP"] + "." + prev["DOMAIN"], next["API_GROUP"] + "." + next["DOMAIN"]},
		{prev["DOMAIN"], next["DOMAIN"]},
		{prev["DISPLAY_NAME"], next["DISPLAY_NAME"]},
		{strings.ToUpper(prev["NAME"]), strings.ToUpper(next["NAME"])},
		{prev["NAME"], next["NAME"]},
		{prev["CLI_NAME"], next["CLI_NAME"]},
	}

	var out []pair
	seen := map[string]bool{}
	for _, p := range candidates {
		if p.from == p.to || seen[p.from] {
			continue
		}
		seen[p.from] = true
		out = append(out, p)
	}
	slices.SortStableFunc(out, func(a, b pair) int {
		return cmp.Compare(len(b.from), len(a.from)) // longest first
	})
	return out
}

func apply(s string, pairs []pair) string {
	for i, p := range pairs {
		s = strings.ReplaceAll(s, p.from, placeholder(i))
	}
	for i, p := range pairs {
		s = strings.ReplaceAll(s, placeholder(i), p.to)
	}
	return s
}

func placeholder(i int) string {
	return fmt.Sprintf("\x00%d\x00", i)
}

func repoFiles() ([]string, error) {
	out, err := exec.Command("git", "ls-files", "-z", "--cached", "--others", "--exclude-standard").Output()
	if err != nil {
		return nil, fmt.Errorf("git ls-files: %w", err)
	}
	var files []string
	for f := range strings.SplitSeq(string(out), "\x00") {
		if f == "" || f == brandFile || f == appliedFile {
			continue
		}
		files = append(files, f)
	}
	return files, nil
}

func rewrite(path string, pairs []pair) (bool, error) {
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil || info.IsDir() {
		return false, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return false, err
	}

	if bytes.IndexByte(data, 0) >= 0 {
		return false, nil
	}

	out := apply(string(data), pairs)
	if out == string(data) {
		return false, nil
	}
	return true, os.WriteFile(path, []byte(out), info.Mode().Perm())
}

func rename(path string, pairs []pair) (bool, error) {
	target := apply(path, pairs)
	if target == path {
		return false, nil
	}
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return false, nil
	}

	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return false, err
	}
	if err := os.Rename(path, target); err != nil {
		return false, err
	}

	for dir := filepath.Dir(path); dir != "."; dir = filepath.Dir(dir) {
		if os.Remove(dir) != nil {
			break
		}
	}
	return true, nil
}

func generate(b map[string]string) error {
	var buf bytes.Buffer
	fmt.Fprintf(&buf, "// Code generated by hack/rebrand from %s. DO NOT EDIT.\n\n", brandFile)
	buf.WriteString("package brand\n\n// Base product names.\nconst (\n")
	for _, f := range []struct{ name, key string }{
		{"Name", "NAME"},
		{"DisplayName", "DISPLAY_NAME"},
		{"CLIName", "CLI_NAME"},
		{"Domain", "DOMAIN"},
		{"APIGroupShort", "API_GROUP"},
		{"GitHubOrg", "GITHUB_ORG"},
		{"Module", "MODULE"},
	} {
		fmt.Fprintf(&buf, "%s = %q\n", f.name, b[f.key])
	}
	buf.WriteString(")\n")

	src, err := format.Source(buf.Bytes())
	if err != nil {
		return err
	}

	if err := os.MkdirAll(filepath.Dir(genFile), 0o755); err != nil {
		return err
	}

	return os.WriteFile(genFile, src, 0o644)
}

func copyFile(from, to string) error {
	data, err := os.ReadFile(from)
	if err != nil {
		return err
	}
	return os.WriteFile(to, data, 0o644)
}
