package web

import (
	"encoding/json"
	"net/http"
	"testing"
)

func TestDiagRequiresAuth(t *testing.T) {
	_, ts, _ := newServer(t)
	res, err := http.Get(ts.URL + "/api/diag")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 401 {
		t.Fatalf("diag without auth = %d", res.StatusCode)
	}
}

func TestDiagReportsProcessAndClientStats(t *testing.T) {
	old := processRSSBytes
	processRSSBytes = func(pid int) (int64, bool) {
		if pid == 4242 {
			return 123 * 1024 * 1024, true
		}
		return 0, false
	}
	t.Cleanup(func() { processRSSBytes = old })

	s, ts, _ := newServer(t)
	if got := s.cfg.Client.PID(); got != 0 {
		t.Fatalf("client pid before start = %d, want 0", got)
	}

	res := request(t, ts, "GET", "/api/diag", nil, nil)
	if res.StatusCode != 200 {
		t.Fatalf("diag status %d", res.StatusCode)
	}
	var body struct {
		OK          bool   `json:"ok"`
		CdxRSSBytes int64  `json:"cdxRssBytes"`
		Goroutines  int    `json:"goroutines"`
		UptimeMs    int64  `json:"uptimeMs"`
		Threads     int    `json:"threads"`
		AppServer   struct {
			PID      int   `json:"pid"`
			RSSBytes *int64 `json:"rssBytes"`
		} `json:"appServer"`
	}
	if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if !body.OK || body.Goroutines <= 0 || body.AppServer.PID != 0 || body.AppServer.RSSBytes != nil {
		t.Fatalf("diag body = %+v", body)
	}
	if body.CdxRSSBytes <= 0 {
		t.Fatalf("cdxRssBytes = %d", body.CdxRSSBytes)
	}
}

func TestReadProcessRSSParsesPSStyleOutput(t *testing.T) {
	if rss, ok := readProcessRSSBytes(0); ok || rss != 0 {
		t.Fatalf("pid 0 rss = %d ok=%v", rss, ok)
	}
	old := runPS
	runPS = func(pid int) (string, error) { return "  2048\n", nil }
	t.Cleanup(func() { runPS = old })
	rss, ok := readProcessRSSBytes(123)
	if !ok || rss != 2048*1024 {
		t.Fatalf("rss = %d ok=%v", rss, ok)
	}
	runPS = func(pid int) (string, error) { return "not-a-number", nil }
	if _, ok := readProcessRSSBytes(123); ok {
		t.Fatal("garbage ps output should not parse")
	}
}
