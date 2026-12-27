// Caston · 核对分段下载、响应范围与截断内容处理。

package feishu

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

type mediaRoundTrip func(*http.Request) (*http.Response, error)

func (f mediaRoundTrip) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func downloadClient(handler http.HandlerFunc) *Client {
	return &Client{token: "fixture", expires: time.Now().Add(time.Hour), HTTP: &http.Client{Transport: mediaRoundTrip(func(req *http.Request) (*http.Response, error) {
		w := httptest.NewRecorder()
		handler(w, req)
		return w.Result(), nil
	})}}
}

func TestMissingContentRange(t *testing.T) {
	for _, tc := range []struct {
		name, kind string
		status     int
		body       string
		wantOK     bool
	}{
		{"file retries once", "file", 200, "abcdef", true},
		{"file still partial", "file", 206, "abc", false},
		{"file over limit", "file", 200, "abcdefg", false},
		{"image still partial", "image", 206, "abc", false},
		{"image over limit", "image", 200, "abcdefg", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			requests := 0
			client := downloadClient(func(w http.ResponseWriter, r *http.Request) {
				requests++
				if requests == 1 && tc.kind == "file" {
					if r.Header.Get("Range") != "bytes=0-5" {
						t.Fatal("expected initial range request")
					}
					w.WriteHeader(http.StatusPartialContent)
					io.WriteString(w, "xyz")
					return
				}
				if r.Header.Get("Range") != "" || requests > 2 {
					t.Fatal("unexpected retry or range")
				}
				w.WriteHeader(tc.status)
				io.WriteString(w, tc.body)
			})
			dest := filepath.Join(t.TempDir(), "download")
			n, err := client.Download(context.Background(), Resource{"m", "k", "f", tc.kind}, dest, 6)
			if (err == nil) != tc.wantOK {
				t.Fatalf("unexpected result: n=%d err=%v", n, err)
			}
			if tc.wantOK {
				data, err := os.ReadFile(dest)
				if err != nil || n != 6 || string(data) != tc.body {
					t.Fatal("unverified bytes included in download")
				}
			}
		})
	}
}

func TestChunkedResource(t *testing.T) {
	for _, bad := range []bool{false, true} {
		client := downloadClient(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Range") == "bytes=0-5" {
				w.Header().Set("Content-Range", "bytes 0-2/6")
				w.WriteHeader(206)
				io.WriteString(w, "abc")
			} else {
				w.Header().Set("Content-Range", "bytes 3-5/6")
				w.WriteHeader(206)
				if !bad {
					io.WriteString(w, "def")
				}
			}
		})
		dest := filepath.Join(t.TempDir(), "download")
		n, err := client.Download(context.Background(), Resource{"m", "k", "f", "file"}, dest, 6)
		if bad {
			if err == nil {
				t.Fatal("accepted truncation")
			}
			continue
		}
		data, e := os.ReadFile(dest)
		if n != 6 || err != nil || e != nil || string(data) != "abcdef" {
			t.Fatal(n, err, e)
		}
	}
}
