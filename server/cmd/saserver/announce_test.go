package main

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"sa/server/internal/world"
)

// 公告檔即時讀：改檔後下一個請求即見新內容，唔使重啟；檔唔存在回 404。
func TestAnnounceHandlerReadsFileEachRequest(t *testing.T) {
	path := filepath.Join(t.TempDir(), "announce.json")
	if err := os.WriteFile(path, []byte(`{"pages":[["舊",["一"]]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	h := announceHandler(path, nil)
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

// 維護模式開住：登入公告第一頁長顯示維護公告（GM 改字即時跟），重新開放即消失；
// 公告檔唔存在都照出維護頁。
func TestAnnounceHandlerMaintenancePage(t *testing.T) {
	path := filepath.Join(t.TempDir(), "announce.json")
	if err := os.WriteFile(path, []byte(`{"pages":[["歡迎",["一"]]]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	mgr := world.NewMaintenanceManager(nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	h := announceHandler(path, mgr)
	get := func() (int, string) {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/announce.json", nil))
		return rec.Code, rec.Body.String()
	}
	firstTitle := func(body string) string {
		var obj struct {
			Pages [][2]json.RawMessage `json:"pages"`
		}
		if err := json.Unmarshal([]byte(body), &obj); err != nil || len(obj.Pages) == 0 {
			t.Fatalf("公告唔係預期格式：%s", body)
		}
		var title string
		_ = json.Unmarshal(obj.Pages[0][0], &title)
		return title
	}
	if _, body := get(); firstTitle(body) != "歡迎" {
		t.Fatalf("未開維護應照出原公告：%s", body)
	}
	if _, err := mgr.SetText("今晚 2 點維護"); err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.Set(true); err != nil {
		t.Fatal(err)
	}
	code, body := get()
	if code != 200 || firstTitle(body) != "維護公告" || !strings.Contains(body, "今晚 2 點維護") || !strings.Contains(body, "歡迎") {
		t.Fatalf("開維護應第一頁維護公告+保留原公告：%d %s", code, body)
	}
	if _, err := mgr.SetText("維護延長"); err != nil {
		t.Fatal(err)
	}
	if _, body := get(); !strings.Contains(body, "維護延長") {
		t.Fatalf("GM 改字應即時跟：%s", body)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if code, body := get(); code != 200 || firstTitle(body) != "維護公告" {
		t.Fatalf("公告檔唔存在都應出維護頁：%d %s", code, body)
	}
	if _, err := mgr.Set(false); err != nil {
		t.Fatal(err)
	}
	if code, _ := get(); code != 404 {
		t.Fatalf("重新開放後回復原行為（檔唔存在 404）：%d", code)
	}
}
