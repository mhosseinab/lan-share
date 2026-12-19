package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func testApp(t *testing.T, token string, readOnly bool) app {
	t.Helper()
	store, err := newStorage(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	_, network, _ := net.ParseCIDR("192.168.1.0/24")
	return app{config: config{token: token, readOnly: readOnly, maxUpload: 1 << 20}, store: store, policy: networkPolicy{hosts: map[string]bool{"127.0.0.1:8080": true, "192.168.1.10:8080": true}, localIPs: map[string]bool{"192.168.1.10": true}, networks: []*net.IPNet{network}, links: []endpoint{{"eth0", "http://192.168.1.10:8080/"}}}, open: func(string) error { return nil }, stop: func() {}}
}
func request(a app, method, path, peerAddr string, body io.Reader, headers map[string]string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "http://127.0.0.1:8080"+path, body)
	r.RemoteAddr = peerAddr
	for k, v := range headers {
		if k == "Host" {
			r.Host = v
		} else {
			r.Header.Set(k, v)
		}
	}
	w := httptest.NewRecorder()
	a.handler().ServeHTTP(w, r)
	return w
}

const localPeer = "127.0.0.1:54321"
const lanPeer = "192.168.1.20:54321"

func multipartBody(t *testing.T, name, contents string) (*bytes.Buffer, map[string]string) {
	t.Helper()
	b := new(bytes.Buffer)
	mw := multipart.NewWriter(b)
	part, err := mw.CreateFormFile("files", name)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = io.WriteString(part, contents); err != nil {
		t.Fatal(err)
	}
	if err = mw.Close(); err != nil {
		t.Fatal(err)
	}
	return b, map[string]string{"Content-Type": mw.FormDataContentType(), "X-LAN-Share": "1"}
}
func TestConfig(t *testing.T) {
	c, err := parseConfig(nil, io.Discard)
	if err != nil || c.port != 0 || c.token != "" || c.maxUpload != 32*gib || c.basePath() != "/" {
		t.Fatalf("defaults: %+v %v", c, err)
	}
	c, err = parseConfig([]string{"--port", "8080", "--token", "abc_123", "--dir", t.TempDir(), "--read-only", "--no-browser"}, io.Discard)
	if err != nil || c.port != 8080 || c.basePath() != "/s/abc_123/" || !c.readOnly || !c.noBrowser {
		t.Fatalf("flags: %+v %v", c, err)
	}
	for _, args := range [][]string{{"--port", "80"}, {"--port", "65536"}, {"--token", "a/b"}, {"--bind", "::1"}, {"--max-upload-gib", "0"}, {"unexpected"}} {
		if _, err := parseConfig(args, io.Discard); err == nil {
			t.Errorf("accepted %v", args)
		}
	}
}
func TestRoutesAndPolicy(t *testing.T) {
	a := testApp(t, "secret", false)
	for _, tc := range []struct {
		method, path, peer string
		headers            map[string]string
		code               int
	}{
		{"GET", "/", localPeer, nil, 404}, {"GET", "/s/wrong/", localPeer, nil, 404}, {"GET", "/s/secret/", lanPeer, nil, 200}, {"GET", "/s/secret/assets/app.js", lanPeer, nil, 200}, {"GET", "/assets/app.js", lanPeer, nil, 404}, {"GET", "/s/secret/", "8.8.8.8:1234", nil, 403}, {"GET", "/s/secret/", localPeer, map[string]string{"Host": "evil.example"}, 403}, {"POST", "/s/secret/stop", lanPeer, map[string]string{"X-LAN-Share": "1"}, 404}, {"POST", "/s/secret/stop", localPeer, nil, 403}, {"POST", "/s/secret/stop", localPeer, map[string]string{"X-LAN-Share": "1", "Origin": "http://evil.example"}, 403}, {"POST", "/s/secret/stop", localPeer, map[string]string{"X-LAN-Share": "1"}, 200}, {"GET", "/s/secret/file/../go.mod", lanPeer, nil, 404},
	} {
		w := request(a, tc.method, tc.path, tc.peer, nil, tc.headers)
		if w.Code != tc.code {
			t.Errorf("%s %s: got %d want %d", tc.method, tc.path, w.Code, tc.code)
		}
	}
	for _, p := range []string{localPeer, lanPeer} {
		w := request(a, "GET", "/s/secret/", p, nil, nil)
		if !strings.Contains(w.Body.String(), `<dialog id="share-dialog"`) || !strings.Contains(w.Body.String(), `id="share"`) {
			t.Fatal("modal missing")
		}
		if strings.Contains(w.Body.String(), `id="stop"`) != (p == localPeer) {
			t.Fatal("host controls wrong")
		}
	}
}
func TestUploadAndDownload(t *testing.T) {
	a := testApp(t, "", false)
	for i := 0; i < 2; i++ {
		b, h := multipartBody(t, "hello + ü.txt", "hello world")
		w := request(a, "POST", "/upload", lanPeer, b, h)
		if w.Code != 200 {
			t.Fatalf("upload %d: %s", w.Code, w.Body)
		}
		var result uploadResult
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil || len(result.Saved) != 1 {
			t.Fatalf("result: %+v %v", result, err)
		}
	}
	for _, path := range []string{"/file/hello%20+%20%C3%BC.txt", "/file/hello%20+%20%C3%BC%20%281%29.txt"} {
		w := request(a, "GET", path, lanPeer, nil, nil)
		if w.Code != 200 || w.Body.String() != "hello world" || !strings.HasPrefix(w.Header().Get("Content-Disposition"), "attachment") {
			t.Fatalf("download: %d %s", w.Code, w.Body)
		}
	}
	b, h := multipartBody(t, "../escape.txt", "x")
	if w := request(a, "POST", "/upload", lanPeer, b, h); w.Code != 400 {
		t.Fatalf("path upload: %d", w.Code)
	}
	a.config.maxUpload = 1024
	b, h = multipartBody(t, "large.txt", strings.Repeat("x", 4096))
	if w := request(a, "POST", "/upload", lanPeer, b, h); w.Code != 413 {
		t.Fatalf("limit: %d %s", w.Code, w.Body)
	}
	if _, err := os.Stat(filepath.Join(a.store.dir, "large.txt")); !os.IsNotExist(err) {
		t.Fatal("partial file published")
	}
	a.config.readOnly = true
	b, h = multipartBody(t, "blocked.txt", "x")
	if w := request(a, "POST", "/upload", lanPeer, b, h); w.Code != 403 {
		t.Fatal("read-only bypass")
	}
	if w := request(a, "GET", "/", lanPeer, nil, nil); strings.Contains(w.Body.String(), `id="picker"`) {
		t.Fatal("read-only UI has upload")
	}
}
func TestStorage(t *testing.T) {
	a := testApp(t, "", false)
	external := filepath.Join(t.TempDir(), "secret.txt")
	if err := os.WriteFile(external, []byte("secret"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(external, filepath.Join(a.store.dir, "link.txt")); err != nil {
		t.Fatal(err)
	}
	if w := request(a, "GET", "/file/link.txt", lanPeer, nil, nil); w.Code != 404 {
		t.Fatal("symlink exposed")
	}
	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if _, err := a.store.save("same.txt", strings.NewReader(fmt.Sprint(i))); err != nil {
				t.Error(err)
			}
		}(i)
	}
	wg.Wait()
	files, err := a.store.list()
	if err != nil || len(files) != 12 {
		t.Fatalf("concurrent saves: %d %v", len(files), err)
	}
}
