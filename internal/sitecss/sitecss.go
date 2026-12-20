// Package sitecss gives the address of the shared style sheet of mapus,
// static/css/site.css (mapus#3311): the production section takes its fonts, colours and
// text roles from it.
//
// nginx and the browser keep /static for a long time, keyed by the full
// address, so the address has to change with the file. nginx drops a number
// after /static/css/, and the number here is the CRC-32 of the file the stand
// of mapus serves: the stand mounts its static/css read only into the
// container, and the sum is taken again whenever the file changes.
package sitecss

import (
	"hash/crc32"
	"log/slog"
	"os"
	"strconv"
	"sync"
	"time"
)

// Plain is the address without a number: index.html names the file so, and
// it is the answer when the file cannot be read (dev, a stand without mapus).
const Plain = "/static/css/site.css"

// Sheet is the shared style sheet of one stand.
type Sheet struct {
	file   string
	logger *slog.Logger

	mu      sync.Mutex
	modTime time.Time
	size    int64
	href    string
	missing bool
}

// New watches file; an empty file means there is no sheet to number.
func New(file string, logger *slog.Logger) *Sheet {
	return &Sheet{file: file, logger: logger, href: Plain}
}

// Href is the address of the sheet: /static/css/<crc32>/site.css, or Plain
// when the file cannot be read.
func (s *Sheet) Href() string {
	if s == nil || s.file == "" {
		return Plain
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	st, err := os.Stat(s.file)
	if err == nil && !s.missing && s.href != Plain && st.ModTime().Equal(s.modTime) && st.Size() == s.size {
		return s.href
	}
	var data []byte
	if err == nil {
		data, err = os.ReadFile(s.file)
	}
	if err != nil {
		if !s.missing && s.logger != nil {
			s.logger.Warn("shared style sheet unreadable, linking it without a number", "file", s.file, "error", err)
		}
		s.missing, s.href = true, Plain
		return s.href
	}
	if s.missing && s.logger != nil {
		s.logger.Info("shared style sheet is back", "file", s.file)
	}
	s.missing, s.modTime, s.size = false, st.ModTime(), st.Size()
	s.href = "/static/css/" + strconv.FormatUint(uint64(crc32.ChecksumIEEE(data)), 10) + "/site.css"
	return s.href
}
