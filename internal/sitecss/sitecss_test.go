package sitecss

import (
	"hash/crc32"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

func numbered(data string) string {
	return "/static/css/" + strconv.FormatUint(uint64(crc32.ChecksumIEEE([]byte(data))), 10) + "/site.css"
}

func TestHrefIsTheSumOfTheFile(t *testing.T) {
	file := filepath.Join(t.TempDir(), "site.css")
	if err := os.WriteFile(file, []byte("a{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	s := New(file, nil)
	if got, want := s.Href(), numbered("a{}"); got != want {
		t.Fatalf("Href = %q, want %q", got, want)
	}
	// The number is what nginx drops: digits only.
	if got := s.Href(); got == Plain || got != numbered("a{}") {
		t.Fatalf("second Href = %q", got)
	}
}

func TestHrefFollowsTheFile(t *testing.T) {
	file := filepath.Join(t.TempDir(), "site.css")
	if err := os.WriteFile(file, []byte("a{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	s := New(file, nil)
	before := s.Href()
	// A deploy of mapus replaces the file; its time moves on.
	if err := os.WriteFile(file, []byte("a{color:red}"), 0o644); err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(time.Second)
	if err := os.Chtimes(file, later, later); err != nil {
		t.Fatal(err)
	}
	after := s.Href()
	if after == before || after != numbered("a{color:red}") {
		t.Fatalf("Href after the change = %q (before %q)", after, before)
	}
}

func TestHrefWithoutTheFileIsPlain(t *testing.T) {
	file := filepath.Join(t.TempDir(), "site.css")
	s := New(file, nil)
	if got := s.Href(); got != Plain {
		t.Fatalf("Href of a missing file = %q", got)
	}
	// It comes back once the file is there.
	if err := os.WriteFile(file, []byte("b{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := s.Href(); got != numbered("b{}") {
		t.Fatalf("Href after the file came = %q", got)
	}
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if got := s.Href(); got != Plain {
		t.Fatalf("Href after the file went = %q", got)
	}
	var none *Sheet
	if none.Href() != Plain || New("", nil).Href() != Plain {
		t.Fatal("no sheet must link the plain address")
	}
}
