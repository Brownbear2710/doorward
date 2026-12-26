package services

import (
	"encoding/json"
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
			{"name": "Docs", "url": "https://example.test/docs", "icon": "fa-solid fa-book", "description": "Project documentation", "category": "Reference", "favorite": true},
			{"name": "ASCII Studio", "url": "/ascii/", "icon": "fa-solid fa-font", "proxy": "/ascii", "target": "http://127.0.0.1:2710", "redirect": true},
			{"name": "Media", "url": "/media/", "icon": "fa-solid fa-photo-film", "accent": "#ff8800", "cover": "data:image/png;base64,iVBORw0KGgo="}
		]`)

		list, err := LoadFile(path)
		if err != nil {
			t.Fatalf("LoadFile: %v", err)
		}
		want := []Service{
			{Name: "Router", URL: "http://10.0.0.1", Icon: "fa-solid fa-wifi"},
			{Name: "Docs", URL: "https://example.test/docs", Icon: "fa-solid fa-book", Description: "Project documentation", Category: "Reference", Favorite: true},
			{Name: "ASCII Studio", URL: "/ascii/", Icon: "fa-solid fa-font", Proxy: "/ascii", Target: "http://127.0.0.1:2710", Redirect: true},
			{Name: "Media", URL: "/media/", Icon: "fa-solid fa-photo-film", Accent: "#ff8800", Cover: "data:image/png;base64,iVBORw0KGgo="},
		}
		if len(list) != len(want) {
			t.Fatalf("len(list) = %d, want %d", len(list), len(want))
		}
		// Full struct equality also proves redirect, accent, description,
		// category, favorite and cover survive the JSON round trip.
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
		// Services without a cover keep it empty.
		for _, i := range []int{0, 1, 2} {
			if list[i].Cover != "" {
				t.Errorf("list[%d].Cover = %q, want empty", i, list[i].Cover)
			}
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
			"malformed json":             `{"name":`,
			"null is not a list":         `null`,
			"incomplete service":         `[{"name": "Router"}]`,
			"redirect without proxy":     `[{"name": "A", "url": "/a", "icon": "i", "redirect": true}]`,
			"accent not a colour":        `[{"name": "A", "url": "/a", "icon": "i", "accent": "teal"}]`,
			"accent too short":           `[{"name": "A", "url": "/a", "icon": "i", "accent": "#12345"}]`,
			"category padded":            `[{"name": "A", "url": "/a", "icon": "i", "category": " Network "}]`,
			"category over 40 runes":     `[{"name": "A", "url": "/a", "icon": "i", "category": "` + strings.Repeat("a", 41) + `"}]`,
			"description padded":         `[{"name": "A", "url": "/a", "icon": "i", "description": " Docs "}]`,
			"description over 120 runes": `[{"name": "A", "url": "/a", "icon": "i", "description": "` + strings.Repeat("a", 121) + `"}]`,
			"cover not a data URL":       `[{"name": "A", "url": "/a", "icon": "i", "cover": "https://example.test/cover.png"}]`,
			"cover unsupported MIME":     `[{"name": "A", "url": "/a", "icon": "i", "cover": "data:image/svg+xml;base64,PHN2Zz4="}]`,
			"cover malformed base64":     `[{"name": "A", "url": "/a", "icon": "i", "cover": "data:image/png;base64,@@@@"}]`,
			"cover empty base64":         `[{"name": "A", "url": "/a", "icon": "i", "cover": "data:image/png;base64,"}]`,
			"cover whitespace in base64": `[{"name": "A", "url": "/a", "icon": "i", "cover": "data:image/png;base64,iVBO Rw0KGgo="}]`,
			"cover over 300 KiB":         `[{"name": "A", "url": "/a", "icon": "i", "cover": "data:image/png;base64,` + strings.Repeat("AAAA", 80000) + `"}]`,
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

	t.Run("empty description is accepted and stays empty", func(t *testing.T) {
		list, err := LoadFile(write(t, "description-empty.json", `[{"name":"A","url":"/a","icon":"i","description":""}]`))
		if err != nil {
			t.Fatalf("LoadFile rejected an empty description: %v", err)
		}
		if got := list[0].Description; got != "" {
			t.Errorf("Description = %q, want empty", got)
		}
	})

	t.Run("description of 120 runes is accepted", func(t *testing.T) {
		description := strings.Repeat("é", 120)
		list, err := LoadFile(write(t, "description-max.json", `[{"name":"A","url":"/a","icon":"i","description":"`+description+`"}]`))
		if err != nil {
			t.Fatalf("LoadFile rejected a 120-rune description: %v", err)
		}
		if got := list[0].Description; got != description {
			t.Errorf("Description = %q, want %q", got, description)
		}
	})

	t.Run("description error names the field", func(t *testing.T) {
		for _, content := range []string{
			`[{"name": "A", "url": "/a", "icon": "i", "description": " Docs "}]`,
			`[{"name": "A", "url": "/a", "icon": "i", "description": "` + strings.Repeat("a", 121) + `"}]`,
		} {
			_, err := LoadFile(write(t, "description-bad.json", content))
			if err == nil || !strings.Contains(err.Error(), "service 1: description must be 1-120 characters without surrounding whitespace") {
				t.Fatalf("err = %v, want a description message naming the field", err)
			}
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

	t.Run("cover error names the field", func(t *testing.T) {
		_, err := LoadFile(write(t, "cover-bad.json", `[{"name": "A", "url": "/a", "icon": "i", "cover": "data:image/svg+xml;base64,PHN2Zz4="}]`))
		if err == nil || !strings.Contains(err.Error(), "service 1: cover must be a base64 png, jpeg, webp or gif data URL up to 300 KiB") {
			t.Fatalf("err = %v, want a cover message naming the field", err)
		}
	})

	t.Run("cover is accepted unchanged", func(t *testing.T) {
		cover := "data:image/webp;base64,iVBORw0KGgo="
		list, err := LoadFile(write(t, "cover-valid.json", `[{"name":"A","url":"/a","icon":"i","cover":"`+cover+`"}]`))
		if err != nil {
			t.Fatalf("LoadFile rejected a valid cover: %v", err)
		}
		if got := list[0].Cover; got != cover {
			t.Errorf("Cover = %q, want %q", got, cover)
		}
	})

	t.Run("start stop commands and workDir round trip", func(t *testing.T) {
		workDir := filepath.Join(t.TempDir(), "srv", "demo")
		want := []Service{
			{Name: "Demo", URL: "/demo/", Icon: "fa-solid fa-play", StartCommand: "npm start", StopCommand: "npm stop", WorkDir: workDir},
			{Name: "Plain", URL: "/plain", Icon: "fa-solid fa-link"},
		}
		data, err := json.Marshal(want)
		if err != nil {
			t.Fatalf("Marshal: %v", err)
		}
		list, err := LoadFile(write(t, "commands.json", string(data)))
		if err != nil {
			t.Fatalf("LoadFile: %v", err)
		}
		if len(list) != len(want) {
			t.Fatalf("len(list) = %d, want %d", len(list), len(want))
		}
		for i := range want {
			if list[i] != want[i] {
				t.Errorf("list[%d] = %+v, want %+v", i, list[i], want[i])
			}
		}
		// An entry without commands keeps all three fields empty.
		if list[1].StartCommand != "" || list[1].StopCommand != "" || list[1].WorkDir != "" {
			t.Errorf("list[1] = %+v, want empty startCommand, stopCommand and workDir", list[1])
		}
		// Empty command fields are omitted when marshalled back to JSON.
		plain, err := json.Marshal(list[1])
		if err != nil {
			t.Fatalf("Marshal plain: %v", err)
		}
		for _, key := range []string{"startCommand", "stopCommand", "workDir"} {
			if strings.Contains(string(plain), `"`+key+`"`) {
				t.Errorf("plain JSON = %s, want %s omitted", plain, key)
			}
		}
	})

	t.Run("command and workDir errors name the field", func(t *testing.T) {
		for _, tc := range []struct {
			name    string
			content string
			want    string
		}{
			{"startCommand padded", `[{"name": "A", "url": "/a", "icon": "i", "startCommand": " npm start "}]`, "service 1: startCommand must be 1-500 characters without surrounding whitespace"},
			{"startCommand over 500 runes", `[{"name": "A", "url": "/a", "icon": "i", "startCommand": "` + strings.Repeat("a", 501) + `"}]`, "service 1: startCommand must be 1-500 characters without surrounding whitespace"},
			{"stopCommand padded", `[{"name": "A", "url": "/a", "icon": "i", "stopCommand": " npm stop "}]`, "service 1: stopCommand must be 1-500 characters without surrounding whitespace"},
			{"stopCommand over 500 runes", `[{"name": "A", "url": "/a", "icon": "i", "stopCommand": "` + strings.Repeat("a", 501) + `"}]`, "service 1: stopCommand must be 1-500 characters without surrounding whitespace"},
			{"workDir relative", `[{"name": "A", "url": "/a", "icon": "i", "workDir": "srv/demo"}]`, "service 1: workDir must be an absolute path without surrounding whitespace"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				_, err := LoadFile(write(t, "command-bad.json", tc.content))
				if err == nil || !strings.Contains(err.Error(), tc.want) {
					t.Fatalf("err = %v, want %q", err, tc.want)
				}
			})
		}
	})

	t.Run("padded workDir is rejected", func(t *testing.T) {
		workDir := " " + filepath.Join(t.TempDir(), "srv", "demo") + " "
		content, err := json.Marshal([]Service{{Name: "A", URL: "/a", Icon: "i", WorkDir: workDir}})
		if err != nil {
			t.Fatalf("Marshal: %v", err)
		}
		_, err = LoadFile(write(t, "workdir-padded.json", string(content)))
		if err == nil || !strings.Contains(err.Error(), "service 1: workDir must be an absolute path without surrounding whitespace") {
			t.Fatalf("err = %v, want a workDir message naming the field", err)
		}
	})

	t.Run("500-rune commands and absolute workDir are accepted", func(t *testing.T) {
		start := strings.Repeat("é", 500)
		stop := strings.Repeat("é", 500)
		workDir := filepath.Join(t.TempDir(), "srv", "demo")
		want := []Service{{Name: "A", URL: "/a", Icon: "i", StartCommand: start, StopCommand: stop, WorkDir: workDir}}
		data, err := json.Marshal(want)
		if err != nil {
			t.Fatalf("Marshal: %v", err)
		}
		list, err := LoadFile(write(t, "commands-max.json", string(data)))
		if err != nil {
			t.Fatalf("LoadFile rejected 500-rune commands and an absolute workDir: %v", err)
		}
		if list[0].StartCommand != start || list[0].StopCommand != stop || list[0].WorkDir != workDir {
			t.Errorf("list[0] = %+v, want %+v", list[0], want[0])
		}
	})

	t.Run("empty commands and workDir are accepted and stay empty", func(t *testing.T) {
		list, err := LoadFile(write(t, "commands-empty.json", `[{"name":"A","url":"/a","icon":"i","startCommand":"","stopCommand":"","workDir":""}]`))
		if err != nil {
			t.Fatalf("LoadFile rejected empty command fields: %v", err)
		}
		if list[0].StartCommand != "" || list[0].StopCommand != "" || list[0].WorkDir != "" {
			t.Errorf("list[0] = %+v, want empty startCommand, stopCommand and workDir", list[0])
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
