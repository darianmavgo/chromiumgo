package store

import (
	"context"
	"path/filepath"
	"testing"
)

func TestStoreDownloads(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "dl.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	id, err := st.RecordDownload(context.Background(), DownloadEntry{
		URL:      "https://example.com/report.pdf",
		Filename: "report.pdf",
		SavePath: "/tmp/report.pdf",
		Bytes:    4096,
		Status:   "complete",
	})
	if err != nil || id <= 0 {
		t.Fatalf("RecordDownload: id=%d err=%v", id, err)
	}
	list, err := st.ListDownloads(context.Background(), 10)
	if err != nil {
		t.Fatalf("ListDownloads: %v", err)
	}
	if len(list) != 1 || list[0].Filename != "report.pdf" || list[0].Bytes != 4096 {
		t.Fatalf("unexpected downloads list: %+v", list)
	}
}
