package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
)

func newTestServer(t *testing.T, limit int) string {
	t.Helper()
	srv := httptest.NewServer(newHandler("test", newStore(limit)))
	t.Cleanup(srv.Close)
	return srv.URL
}

// call sends one request and returns the status and the body.
func call(t *testing.T, method, url, body string) (int, string) {
	t.Helper()
	req, err := http.NewRequest(method, url, strings.NewReader(body))
	if err != nil {
		t.Error(err)
		return 0, ""
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Error(err)
		return 0, ""
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	if err != nil {
		t.Error(err)
	}
	return res.StatusCode, strings.TrimSpace(string(b))
}

func expect(t *testing.T, method, url, body string, code int, want string) {
	t.Helper()
	gotCode, got := call(t, method, url, body)
	if gotCode != code || !strings.Contains(got, want) {
		t.Errorf("%s %s: got %d %s, want %d %s", method, url, gotCode, got, code, want)
	}
}

func TestHealthAndRoot(t *testing.T) {
	u := newTestServer(t, 10)
	expect(t, "GET", u+"/healthz", "", 200, `{"status":"ok"}`)
	expect(t, "GET", u+"/", "", 200, `"name":"go-starter"`)
	expect(t, "GET", u+"/", "", 200, `"version":"test"`)
	expect(t, "GET", u+"/", "", 200, `"hint":`)
}

func TestCRUD(t *testing.T) {
	u := newTestServer(t, 10)
	expect(t, "GET", u+"/items", "", 200, "[]")
	expect(t, "POST", u+"/items", `{"name":"a","note":"n","extra":1}`, 201, `{"name":"a","note":"n","id":1}`)
	expect(t, "POST", u+"/items", `{"name":"b"}`, 201, `{"name":"b","note":"","id":2}`)
	expect(t, "GET", u+"/items/1", "", 200, `{"name":"a","note":"n","id":1}`)
	expect(t, "GET", u+"/items", "", 200, `[{"name":"a","note":"n","id":1},{"name":"b","note":"","id":2}]`)
	expect(t, "DELETE", u+"/items/1", "", 204, "")
	expect(t, "GET", u+"/items/1", "", 404, `{"detail":"item not found"}`)
	expect(t, "DELETE", u+"/items/1", "", 404, `{"detail":"item not found"}`)
}

func TestValidation(t *testing.T) {
	u := newTestServer(t, 10)
	for body, want := range map[string]string{
		``:                         `"type":"missing","loc":["body"]`,
		`{`:                        `"type":"json_invalid"`,
		`[]`:                       `"msg":"Input should be a valid dictionary or object to extract fields from"`,
		`null`:                     `"type":"model_attributes_type"`,
		`{}`:                       `"type":"missing","loc":["body","name"]`,
		`{"name":""}`:              `"msg":"String should have at least 1 character"`,
		`{"name":1}`:               `"type":"string_type"`,
		`{"name":"a","note":null}`: `"loc":["body","note"]`,
		`{"name":"` + strings.Repeat("é", 101) + `"}`:             `"type":"string_too_long"`,
		`{"name":"a","note":"` + strings.Repeat("x", 1001) + `"}`: `"type":"string_too_long"`,
	} {
		expect(t, "POST", u+"/items", body, 422, want)
	}
	expect(t, "POST", u+"/items", `{"name":"`+strings.Repeat("é", 100)+`"}`, 201, `"id":1`)
	expect(t, "GET", u+"/items/x", "", 422, `"loc":["path","item_id"]`)
	expect(t, "DELETE", u+"/items/x", "", 422, `"msg":"Input should be a valid integer, unable to parse string as an integer"`)
	expect(t, "POST", u+"/items", strings.Repeat(" ", maxBody+1), 413, `"detail"`)
}

func TestContentType(t *testing.T) {
	for ct, want := range map[string]bool{
		"application/json":                  true,
		"application/json; charset=utf-8":   true,
		"application/merge-patch+json":      true,
		"application/json; charset":         true,
		"":                                  false,
		"text/plain":                        false,
		"application/x-www-form-urlencoded": false,
	} {
		if isJSON(ct) != want {
			t.Errorf("isJSON(%q) = %v, want %v", ct, !want, want)
		}
	}
	u := newTestServer(t, 10)
	res, err := http.Post(u+"/items", "text/plain", strings.NewReader(`{"name":"a"}`))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 422 {
		t.Errorf("text/plain: got %d, want 422", res.StatusCode)
	}
}

func TestMethodsAndUnknownPaths(t *testing.T) {
	u := newTestServer(t, 10)
	for _, p := range []string{"/", "/healthz", "/items"} {
		expect(t, "HEAD", u+p, "", 200, "")
		expect(t, "DELETE", u+p, "", 405, `{"detail":"Method Not Allowed"}`)
	}
	expect(t, "POST", u+"/items/1", "", 405, `{"detail":"Method Not Allowed"}`)
	expect(t, "GET", u+"/nope", "", 404, `{"detail":"Not Found"}`)
}

func TestEdgePaths(t *testing.T) {
	u := newTestServer(t, 10)
	for _, p := range []string{"//items", "/items//1", "/items/../healthz"} {
		expect(t, "GET", u+p, "", 404, `{"detail":"Not Found"}`)
	}
	expect(t, "GET", u+"/items/99999999999999999999", "", 404, `{"detail":"item not found"}`)
}

// stalled is a client that does not read: Write blocks until release is closed.
type stalled struct {
	*httptest.ResponseRecorder
	writing, release chan struct{}
}

func (s stalled) Write(b []byte) (int, error) {
	s.writing <- struct{}{}
	<-s.release
	return len(b), nil
}

func TestListMemoryIsBounded(t *testing.T) {
	s := newStore(maxItems)
	worst := item{Name: strings.Repeat("<", 100), Note: strings.Repeat("<", 1000)}
	for range maxItems {
		s.add(worst)
	}
	h := newHandler("test", s)
	list := func(w http.ResponseWriter) {
		h.ServeHTTP(w, httptest.NewRequest("GET", "/items", nil))
	}
	one := httptest.NewRecorder()
	list(one)
	if total := one.Body.Len() * maxLists; total > 8<<20 {
		t.Errorf("lists in flight can hold %d bytes, want at most 8 MiB", total)
	}

	writing, release := make(chan struct{}), make(chan struct{})
	var wg sync.WaitGroup
	for range maxLists {
		wg.Go(func() { list(stalled{httptest.NewRecorder(), writing, release}) })
		<-writing
	}
	busy := httptest.NewRecorder()
	list(busy)
	if busy.Code != 503 || busy.Header().Get("Retry-After") == "" {
		t.Errorf("list with all slots taken: got %d, want 503 with Retry-After", busy.Code)
	}
	close(release)
	wg.Wait()
	free := httptest.NewRecorder()
	list(free)
	if free.Code != 200 {
		t.Errorf("list after release: got %d, want 200", free.Code)
	}
}

func TestLimitUnderConcurrency(t *testing.T) {
	u := newTestServer(t, 20)
	var wg sync.WaitGroup
	var mu sync.Mutex
	codes := map[int]int{}
	for range 50 {
		wg.Go(func() {
			code, _ := call(t, "POST", u+"/items", `{"name":"a"}`)
			call(t, "GET", u+"/items", "")
			mu.Lock()
			codes[code]++
			mu.Unlock()
		})
	}
	wg.Wait()
	if codes[201] != 20 || codes[507] != 30 {
		t.Fatalf("codes: %v, want 20 x 201 and 30 x 507", codes)
	}
	_, body := call(t, "GET", u+"/items", "")
	var items []item
	if err := json.Unmarshal([]byte(body), &items); err != nil || len(items) != 20 {
		t.Fatalf("list: %v, %d items", err, len(items))
	}
	// A delete frees a place, and an id is never used again.
	expect(t, "DELETE", u+"/items/"+strconv.Itoa(items[0].ID), "", 204, "")
	expect(t, "POST", u+"/items", `{"name":"a"}`, 201, `"id":21`)
}

func TestParseItemRejectsInvalidUTF8(t *testing.T) {
	_, problems := parseItem([]byte("{\"name\":\"a\xff\"}"))
	if len(problems) != 1 || problems[0].Type != "json_invalid" {
		t.Fatalf("problems = %+v", problems)
	}
}
