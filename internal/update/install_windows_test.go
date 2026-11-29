package update

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestApplyRestoresPortableFilesWhenRestartFails(t *testing.T) {
	parent := t.TempDir()
	target := filepath.Join(parent, "radio")
	work := filepath.Join(parent, ".ic-radio-update-test")
	source := filepath.Join(work, "payload")
	write := func(root, name, contents string) {
		t.Helper()
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(contents), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range packageFiles {
		write(target, name, "old "+name)
		write(source, name, "new "+name)
	}
	write(target, "keep.txt", "user data")
	if err := Apply(target, source, work); err == nil {
		t.Fatal("an invalid replacement executable should fail to start")
	}
	for _, name := range append(append([]string{}, packageFiles...), "keep.txt") {
		got, err := os.ReadFile(filepath.Join(target, name))
		if err != nil || (name == "keep.txt" && string(got) != "user data") ||
			(name != "keep.txt" && !strings.HasPrefix(string(got), "old ")) {
			t.Fatalf("%s was not preserved: %q, %v", name, got, err)
		}
	}
}
