package browser

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/darianmavgo/chromiumgo/store"
)

// DownloadURL fetches rawURL asynchronously and saves it into ~/Downloads
// (deduplicating colliding filenames) while recording the entry in SQLite.
func (s *Session) DownloadURL(rawURL, suggestedName string) {
	if s == nil || s.fetcher == nil || strings.TrimSpace(rawURL) == "" {
		return
	}
	f := s.fetcher
	st := s.store
	ctx := s.ctx
	s.Go(func() {
		res, err := f.Get(ctx, rawURL)
		name := sanitizeDownloadFilename(suggestedName, rawURL)
		dir := defaultDownloadsDir()
		_ = os.MkdirAll(dir, 0o755)
		savePath := uniqueDownloadPath(dir, name)
		entry := store.DownloadEntry{
			URL:       rawURL,
			Filename:  filepath.Base(savePath),
			SavePath:  savePath,
			CreatedAt: time.Now().Unix(),
		}
		if err != nil || res == nil {
			entry.Status = "failed"
		} else if werr := os.WriteFile(savePath, res.Body, 0o644); werr != nil {
			entry.Status = "failed"
		} else {
			entry.Bytes = int64(len(res.Body))
			entry.Status = "complete"
		}
		if st != nil {
			_, _ = st.RecordDownload(ctx, entry)
		}
	})
}

func defaultDownloadsDir() string {
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		return filepath.Join(home, "Downloads")
	}
	return os.TempDir()
}

func sanitizeDownloadFilename(suggested, rawURL string) string {
	name := strings.TrimSpace(suggested)
	if name == "" {
		if u, err := url.Parse(rawURL); err == nil {
			name = filepath.Base(u.Path)
		}
	}
	name = filepath.Base(strings.ReplaceAll(name, "\\", "/"))
	if name == "" || name == "." || name == "/" {
		name = "download"
	}
	return name
}

func uniqueDownloadPath(dir, name string) string {
	p := filepath.Join(dir, name)
	if _, err := os.Stat(p); os.IsNotExist(err) {
		return p
	}
	ext := filepath.Ext(name)
	base := strings.TrimSuffix(name, ext)
	for i := 1; i < 1000; i++ {
		cand := filepath.Join(dir, fmt.Sprintf("%s (%d)%s", base, i, ext))
		if _, err := os.Stat(cand); os.IsNotExist(err) {
			return cand
		}
	}
	return p
}
