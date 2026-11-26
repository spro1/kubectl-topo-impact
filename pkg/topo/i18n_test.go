package topo

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// Every message passed to the translator must have a Korean entry, and each
// translation must keep the same formatting verbs as its English key.
func TestKoreanCatalogComplete(t *testing.T) {
	call := regexp.MustCompile(`(?:\b(?:g\.t|g\.warn|tr|section|M)\(|\bTr\([\w.]+,\s*)("(?:[^"\\]|\\.)*")`)
	verbs := regexp.MustCompile(`%[-+# 0-9.]*[a-zA-Z]`)
	root := "../.."
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && (d.Name() == "appendix" || d.Name() == "testdata") {
			return filepath.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		for _, m := range call.FindAllStringSubmatch(string(b), -1) {
			key, err := strconv.Unquote(m[1])
			if err != nil {
				t.Errorf("%s: %v", p, err)
				continue
			}
			k, ok := ko[key]
			if !ok {
				t.Errorf("%s: no Korean translation for %q", p, key)
				continue
			}
			if a, b := verbs.FindAllString(key, -1), verbs.FindAllString(k, -1); strings.Join(a, "") != strings.Join(b, "") {
				t.Errorf("verbs differ for %q: %v vs %v", key, a, b)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if Tr("ko", "deleted by cascade") != "연쇄 삭제됨" || Tr("en", "deleted by cascade") != "deleted by cascade" {
		t.Error("Tr does not switch language")
	}
}
