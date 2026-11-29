package services

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

func TestLoadFile(t *testing.T) {
	dir := t.TempDir()
	write := func(t *testing.T, name, content string) string {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
		return path
	}

	t.Run("valid overrides defaults", func(t *testing.T) {
		path := write(t, "valid.json", `[
			{"name": "Router", "url": "http://10.0.0.1", "icon": "fa-solid fa-wifi"},
			{"name": "Docs", "url": "https://example.test/docs", "icon": "fa-solid fa-book"}
		]`)

		list, err := LoadFile(path)
		if err != nil {
			t.Fatalf("LoadFile: %v", err)
		}
		if len(list) != 2 {
			t.Fatalf("len(list) = %d, want 2", len(list))
		}
		if want := (Service{Name: "Router", URL: "http://10.0.0.1", Icon: "fa-solid fa-wifi"}); list[0] != want {
			t.Errorf("list[0] = %+v, want %+v", list[0], want)
		}
	})

	t.Run("empty list accepted", func(t *testing.T) {
		list, err := LoadFile(write(t, "empty.json", "[]"))
		if err != nil {
			t.Fatalf("LoadFile: %v", err)
		}
		if len(list) != 0 {
			t.Errorf("len(list) = %d, want 0", len(list))
		}
	})

	t.Run("invalid contents", func(t *testing.T) {
		for name, content := range map[string]string{
			"malformed json":     `{"name":`,
			"null is not a list": `null`,
			"incomplete service": `[{"name": "Router"}]`,
		} {
			t.Run(name, func(t *testing.T) {
				if _, err := LoadFile(write(t, "bad.json", content)); err == nil {
					t.Fatal("LoadFile accepted invalid contents")
				}
			})
		}
	})

	t.Run("missing file", func(t *testing.T) {
		_, err := LoadFile(filepath.Join(dir, "absent.json"))
		if !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("err = %v, want fs.ErrNotExist", err)
		}
	})
}
