package services

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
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

	t.Run("valid list", func(t *testing.T) {
		path := write(t, "valid.json", `[
			{"name": "Router", "url": "http://10.0.0.1", "icon": "fa-solid fa-wifi"},
			{"name": "Docs", "url": "https://example.test/docs", "icon": "fa-solid fa-book", "category": "Reference", "favorite": true},
			{"name": "ASCII Studio", "url": "/ascii/", "icon": "fa-solid fa-font", "proxy": "/ascii", "target": "http://127.0.0.1:2710", "redirect": true},
			{"name": "Media", "url": "/media/", "icon": "fa-solid fa-photo-film", "accent": "#ff8800"}
		]`)

		list, err := LoadFile(path)
		if err != nil {
			t.Fatalf("LoadFile: %v", err)
		}
		want := []Service{
			{Name: "Router", URL: "http://10.0.0.1", Icon: "fa-solid fa-wifi"},
			{Name: "Docs", URL: "https://example.test/docs", Icon: "fa-solid fa-book", Category: "Reference", Favorite: true},
			{Name: "ASCII Studio", URL: "/ascii/", Icon: "fa-solid fa-font", Proxy: "/ascii", Target: "http://127.0.0.1:2710", Redirect: true},
			{Name: "Media", URL: "/media/", Icon: "fa-solid fa-photo-film", Accent: "#ff8800"},
		}
		if len(list) != len(want) {
			t.Fatalf("len(list) = %d, want %d", len(list), len(want))
		}
		// Full struct equality also proves redirect, accent, category and favorite
		// survive the JSON round trip.
		for i := range want {
			if list[i] != want[i] {
				t.Errorf("list[%d] = %+v, want %+v", i, list[i], want[i])
			}
		}
		if !list[2].Redirect {
			t.Error("redirect did not round-trip")
		}
		if list[1].Category != "Reference" || !list[1].Favorite {
			t.Errorf("list[1] = %+v, want category Reference and favorite true", list[1])
		}
		// A service without a category keeps it empty and stays a non-favorite.
		if list[0].Category != "" || list[0].Favorite {
			t.Errorf("list[0] = %+v, want an empty category and favorite false", list[0])
		}
	})

	t.Run("former built-in prefixes are accepted", func(t *testing.T) {
		path := write(t, "proxies.json", `[
			{"name": "File Browser", "url": "/filebrowser", "icon": "fa-solid fa-folder", "proxy": "/filebrowser", "target": "http://127.0.0.1:2711"},
			{"name": "ASCII Studio", "url": "/ascii/", "icon": "fa-solid fa-font", "proxy": "/ascii", "target": "http://127.0.0.1:2710", "redirect": true}
		]`)

		list, err := LoadFile(path)
		if err != nil {
			t.Fatalf("LoadFile rejected former built-in prefixes: %v", err)
		}
		if len(list) != 2 {
			t.Fatalf("len(list) = %d, want 2", len(list))
		}
		if list[0].Proxy != "/filebrowser" || list[0].Redirect {
			t.Errorf("list[0] = %+v, want a /filebrowser proxy without redirect", list[0])
		}
		if list[1].Proxy != "/ascii" || !list[1].Redirect {
			t.Errorf("list[1] = %+v, want a redirected /ascii proxy", list[1])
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
			"malformed json":         `{"name":`,
			"null is not a list":     `null`,
			"incomplete service":     `[{"name": "Router"}]`,
			"redirect without proxy": `[{"name": "A", "url": "/a", "icon": "i", "redirect": true}]`,
			"accent not a colour":    `[{"name": "A", "url": "/a", "icon": "i", "accent": "teal"}]`,
			"accent too short":       `[{"name": "A", "url": "/a", "icon": "i", "accent": "#12345"}]`,
			"category padded":        `[{"name": "A", "url": "/a", "icon": "i", "category": " Network "}]`,
			"category over 40 runes": `[{"name": "A", "url": "/a", "icon": "i", "category": "` + strings.Repeat("a", 41) + `"}]`,
		} {
			t.Run(name, func(t *testing.T) {
				if _, err := LoadFile(write(t, "bad.json", content)); err == nil {
					t.Fatal("LoadFile accepted invalid contents")
				}
			})
		}
	})

	t.Run("category error names the field", func(t *testing.T) {
		_, err := LoadFile(write(t, "category-bad.json", `[{"name": "A", "url": "/a", "icon": "i", "category": " Network "}]`))
		if err == nil || !strings.Contains(err.Error(), "service 1: category must be 1-40 characters without surrounding whitespace") {
			t.Fatalf("err = %v, want a category message naming the field", err)
		}
	})

	t.Run("category of 40 runes is accepted", func(t *testing.T) {
		category := strings.Repeat("é", 40)
		list, err := LoadFile(write(t, "category-max.json", `[{"name":"A","url":"/a","icon":"i","category":"`+category+`"}]`))
		if err != nil {
			t.Fatalf("LoadFile rejected a 40-rune category: %v", err)
		}
		if got := list[0].Category; got != category {
			t.Errorf("Category = %q, want %q", got, category)
		}
	})

	t.Run("empty category is accepted and stays empty", func(t *testing.T) {
		list, err := LoadFile(write(t, "category-empty.json", `[{"name":"A","url":"/a","icon":"i","category":""}]`))
		if err != nil {
			t.Fatalf("LoadFile rejected an empty category: %v", err)
		}
		if got := list[0].Category; got != "" {
			t.Errorf("Category = %q, want empty", got)
		}
	})

	t.Run("accent error names the field", func(t *testing.T) {
		_, err := LoadFile(write(t, "accent-bad.json", `[{"name": "A", "url": "/a", "icon": "i", "accent": "teal"}]`))
		if err == nil || !strings.Contains(err.Error(), "service 1: accent must be a #rrggbb colour") {
			t.Fatalf("err = %v, want an accent message naming the field", err)
		}
	})

	t.Run("uppercase accent is accepted unnormalised", func(t *testing.T) {
		list, err := LoadFile(write(t, "accent-upper.json", `[{"name":"A","url":"/a","icon":"i","accent":"#FF8800"}]`))
		if err != nil {
			t.Fatalf("LoadFile rejected an uppercase accent: %v", err)
		}
		if got := list[0].Accent; got != "#FF8800" {
			t.Errorf("Accent = %q, want %q", got, "#FF8800")
		}
	})

	t.Run("missing file", func(t *testing.T) {
		_, err := LoadFile(filepath.Join(dir, "absent.json"))
		if !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("err = %v, want fs.ErrNotExist", err)
		}
	})
}

func TestNewStoreMissingFileIsEmpty(t *testing.T) {
	store := NewStore(filepath.Join(t.TempDir(), "absent.json"))

	if got := store.List(); len(got) != 0 {
		t.Fatalf("List() = %+v, want an empty list", got)
	}
}

func TestNewStoreInvalidFileIsEmpty(t *testing.T) {
	path := filepath.Join(t.TempDir(), "services.json")
	if err := os.WriteFile(path, []byte(`{"name":`), 0o600); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}

	store := NewStore(path)

	if got := store.List(); len(got) != 0 {
		t.Fatalf("List() = %+v, want an empty list", got)
	}
}
