package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

// 公告檔即時讀：改檔後下一個請求即見新內容，唔使重啟；檔唔存在回 404。
func TestAnnounceHandlerReadsFileEachRequest(t *testing.T) {
	path := filepath.Join(t.TempDir(), "announce.json")
	if err := os.WriteFile(path, []byte(`{"pages":[["舊",["一"]]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	h := announceHandler(path)
	get := func() (int, string, string) {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/announce.json", nil))
		return rec.Code, rec.Body.String(), rec.Header().Get("Cache-Control")
	}
	code, body, cache := get()
	if code != 200 || body != `{"pages":[["舊",["一"]]}` || cache != "no-store" {
		t.Fatalf("第一次應回舊公告+no-store，得到 %d %q %q", code, body, cache)
	}
	if err := os.WriteFile(path, []byte(`{"pages":[["新",["二"]]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	code, body, _ = get()
	if code != 200 || body != `{"pages":[["新",["二"]]}` {
		t.Fatalf("改檔後應即時回新公告（唔使重啟），得到 %d %q", code, body)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if code, _, _ := get(); code != 404 {
		t.Fatalf("檔唔存在應回 404，得到 %d", code)
	}
}
