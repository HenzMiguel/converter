package internal

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus/testutil"
)

func TestHTTPMetrics(t *testing.T) {
	m := NewMetrics()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /", HandleIndex)
	mux.HandleFunc("POST /convert", HandleConvert)
	mux.HandleFunc("GET /download/", HandleDownload)
	t.Chdir(t.TempDir())
	if err := os.Mkdir("output", 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("output/test.png", []byte("image"), 0644); err != nil {
		t.Fatal(err)
	}
	h := m.Instrument(mux)
	for _, tc := range []struct {
		method, path, route string
		code                int
	}{
		{"GET", "/", "/", 200},
		{"GET", "/unknown-private-name", "unmatched", 404},
		{"CUSTOM", "/convert", "unmatched", 405},
		{"POST", "/convert", "/convert", 400},
		{"GET", "/download/test.png", "/download/", 200},
		{"GET", "/download/missing.png", "/download/", 404},
	} {
		r := httptest.NewRecorder()
		h.ServeHTTP(r, httptest.NewRequest(tc.method, tc.path, nil))
		if r.Code != tc.code {
			t.Fatalf("%s: status %d", tc.path, r.Code)
		}
		if tc.path == "/download/test.png" && r.Body.String() != "image" {
			t.Fatal("download changed")
		}
	}
	if testutil.ToFloat64(m.active) != 0 {
		t.Fatal("active requests leaked")
	}
	r := httptest.NewRecorder()
	m.Handler().ServeHTTP(r, httptest.NewRequest("GET", "/metrics", nil))
	for _, want := range []string{`method="OTHER",route="unmatched",status="405"`, `route="/download/",status="200"`, "go_goroutines", "process_resident_memory_bytes"} {
		if !strings.Contains(r.Body.String(), want) {
			t.Errorf("missing %s", want)
		}
	}
	if strings.Contains(r.Body.String(), "unknown-private-name") || strings.Contains(r.Body.String(), "test.png") {
		t.Fatal("unbounded labels")
	}
	// The metrics handler is never registered on the public mux.
	r = httptest.NewRecorder()
	h.ServeHTTP(r, httptest.NewRequest("GET", "/metrics", nil))
	if r.Code != 404 {
		t.Fatal("public metrics endpoint exposed")
	}
}

func TestConversionMetrics(t *testing.T) {
	for _, result := range []string{"success", "error", "timeout", "canceled"} {
		t.Run(result, func(t *testing.T) {
			m := NewMetrics()
			ctx := context.Background()
			var err error
			if result != "success" {
				err = errors.New("ffmpeg failed")
			}
			if result == "timeout" {
				var cancel context.CancelFunc
				ctx, cancel = context.WithDeadline(ctx, time.Now().Add(-time.Second))
				defer cancel()
			}
			if result == "canceled" {
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(ctx)
				cancel()
			}
			finish := m.observeConversion("png")
			if testutil.ToFloat64(m.converting) != 1 {
				t.Fatal("missing active conversion")
			}
			finish(ctx, err)
			if testutil.ToFloat64(m.converting) != 0 {
				t.Fatal("active conversion leaked")
			}
			if testutil.ToFloat64(m.conversions.WithLabelValues("png", result)) != 1 {
				t.Fatal("wrong outcome")
			}
		})
	}
}

func TestRejectedUploadDoesNotCountConversion(t *testing.T) {
	old := AppMetrics
	AppMetrics = NewMetrics()
	defer func() { AppMetrics = old }()
	HandleConvert(httptest.NewRecorder(), httptest.NewRequest("POST", "/convert", nil))
	for _, result := range []string{"success", "error", "timeout", "canceled"} {
		if testutil.ToFloat64(AppMetrics.conversions.WithLabelValues("png", result)) != 0 {
			t.Fatal("rejected upload counted")
		}
	}
}
