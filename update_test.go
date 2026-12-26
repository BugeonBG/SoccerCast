package main

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestNewer(t *testing.T) {
	for _, x := range []struct {
		a, b string
		want bool
	}{{"1.0.1", "1.0.0", true}, {"v1.10.0", "1.9.9", true}, {"1.0.0", "1.0.0", false}, {"1.0.0", "1.0.1", false}, {"2.0.0", "개발", false}, {"x", "1.0.0", false}, {"1.0", "0.9.0", false}} {
		if newer(x.a, x.b) != x.want {
			t.Error(x)
		}
	}
}

func TestDownloadAndSwap(t *testing.T) {
	body := strings.Repeat("새 버전", 5000)
	sum := sha256.Sum256([]byte(body))
	good := hex.EncodeToString(sum[:])
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/latest.json":
			w.Write([]byte(`{"version":"1.2.3","files":{"main":{"name":"a.exe","size":10,"sha256":"x"}}}`))
		case "/a.exe":
			w.Write([]byte(body))
		default:
			http.NotFound(w, r)
		}
	}))
	defer ts.Close()
	if r, err := fetchRelease(ts.URL, time.Second); err != nil || r.Version != "1.2.3" || r.Files["main"].Name != "a.exe" {
		t.Fatal(r, err)
	}
	dir := t.TempDir()
	fresh, exe := filepath.Join(dir, "p.new"), filepath.Join(dir, "p.exe")
	last := 0
	n := int64(len(body))
	for _, f := range []ReleaseFile{{"a.exe", n, strings.Repeat("0", 64)}, {"a.exe", n - 1, good}, {"a.exe", n + 5, good}, {"../a.exe", n, good}, {"none.exe", n, good}, {"", 0, ""}} {
		if download(ts.URL, f, fresh, func(int) {}) == nil {
			t.Errorf("받으면 안 되는 파일: %+v", f)
		}
	}
	if err := download(ts.URL, ReleaseFile{"a.exe", n, good}, fresh, func(p int) { last = p }); err != nil || last != 100 {
		t.Fatal(err, last)
	}
	os.WriteFile(exe, []byte("이전"), 0o755)
	if err := swapExe(exe, fresh); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(exe); string(b) != body {
		t.Fatal("바뀌지 않음")
	}
	if swapExe(exe, filepath.Join(dir, "없음")) == nil {
		t.Fatal("없는 파일로 바뀜")
	}
	if b, _ := os.ReadFile(exe); string(b) != body {
		t.Fatal("실패했는데 되돌리지 않음")
	}
}

// 이름이 바뀌어도 프로토타입의 설정 폴더는 그대로여야 한다
func TestDataName(t *testing.T) {
	defer func(v string) { testBuild = v }(testBuild)
	testBuild = ""
	if dataName() != "SoccerCast" || appTitle() != "SoccerCast" {
		t.Error(dataName(), appTitle())
	}
	testBuild = "1"
	if dataName() != "SoccerCast Test" || appTitle() != "SoccerCast 프로토타입" {
		t.Error(dataName(), appTitle())
	}
}
