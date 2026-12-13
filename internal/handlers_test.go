package internal

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHandleIndex(t *testing.T) {
	t.Run("renders the index", func(t *testing.T) {
		recorder := httptest.NewRecorder()
		HandleIndex(recorder, httptest.NewRequest(http.MethodGet, "/", nil))

		if recorder.Code != http.StatusOK {
			t.Fatalf("status = %d, want %d", recorder.Code, http.StatusOK)
		}
		if !strings.Contains(recorder.Body.String(), "png") {
			t.Error("index page does not contain a known output format")
		}
		if strings.Contains(recorder.Body.String(), `value="mp4"`) || strings.Contains(recorder.Body.String(), "video/*") {
			t.Error("index page still offers video conversion")
		}
	})

	t.Run("rejects another path", func(t *testing.T) {
		recorder := httptest.NewRecorder()
		HandleIndex(recorder, httptest.NewRequest(http.MethodGet, "/other", nil))
		if recorder.Code != http.StatusNotFound {
			t.Errorf("status = %d, want %d", recorder.Code, http.StatusNotFound)
		}
	})
}

func TestHandleConvertValidation(t *testing.T) {
	tests := []struct {
		name string
		url  string
		want int
	}{
		{"unknown format", "/convert?format=exe", http.StatusBadRequest},
		{"missing format", "/convert", http.StatusBadRequest},
		{"valid format without file", "/convert?format=png", http.StatusBadRequest},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			request := httptest.NewRequest(http.MethodPost, tt.url, nil)
			HandleConvert(recorder, request)

			if recorder.Code != tt.want {
				t.Fatalf("status = %d, want %d: %s", recorder.Code, tt.want, recorder.Body.String())
			}
			var result convertResult
			if err := json.NewDecoder(recorder.Body).Decode(&result); err != nil {
				t.Fatalf("response is not JSON: %v", err)
			}
			if result.Error == "" {
				t.Error("error response has no error message")
			}
		})
	}
}

func TestHandleConvert(t *testing.T) {
	t.Run("converts using ffmpeg and removes the temporary upload", func(t *testing.T) {
		t.Chdir(t.TempDir())
		for _, dir := range []string{uploadDir, outputDir} {
			if err := os.Mkdir(dir, 0o755); err != nil {
				t.Fatal(err)
			}
		}
		installFakeFFmpeg(t, "cp \"$3\" \"$4\"")

		recorder := httptest.NewRecorder()
		HandleConvert(recorder, conversionRequest(t, "PNG", "source.jpg", []byte{0xff, 0xd8, 0xff, 0xd9}))
		if recorder.Code != http.StatusOK {
			t.Fatalf("status = %d, want %d: %s", recorder.Code, http.StatusOK, recorder.Body.String())
		}

		var result convertResult
		if err := json.NewDecoder(recorder.Body).Decode(&result); err != nil {
			t.Fatal(err)
		}
		if !strings.HasSuffix(result.DownloadName, ".png") {
			t.Errorf("download name = %q, want .png suffix", result.DownloadName)
		}
		output, err := os.ReadFile(filepath.Join(outputDir, result.DownloadName))
		if err != nil {
			t.Fatalf("converted file was not created: %v", err)
		}
		if !bytes.Equal(output, []byte{0xff, 0xd8, 0xff, 0xd9}) {
			t.Errorf("output = %q, want uploaded content", output)
		}
		entries, err := os.ReadDir(uploadDir)
		if err != nil {
			t.Fatal(err)
		}
		if len(entries) != 0 {
			t.Errorf("temporary uploads remain: %v", entries)
		}
	})

	t.Run("reports an unprocessable entity when ffmpeg fails", func(t *testing.T) {
		t.Chdir(t.TempDir())
		for _, dir := range []string{uploadDir, outputDir} {
			if err := os.Mkdir(dir, 0o755); err != nil {
				t.Fatal(err)
			}
		}
		installFakeFFmpeg(t, "exit 1")

		recorder := httptest.NewRecorder()
		HandleConvert(recorder, conversionRequest(t, "png", "source.jpg", []byte{0xff, 0xd8, 0xff, 0xd9}))
		if recorder.Code != http.StatusUnprocessableEntity {
			t.Fatalf("status = %d, want %d", recorder.Code, http.StatusUnprocessableEntity)
		}
		var result convertResult
		if err := json.NewDecoder(recorder.Body).Decode(&result); err != nil {
			t.Fatal(err)
		}
		if result.Error == "" {
			t.Error("expected an error message")
		}
	})
}

func TestHandleConvertRejectsVideoInput(t *testing.T) {
	recorder := httptest.NewRecorder()
	HandleConvert(recorder, conversionRequest(t, "mp4", "source.jpg", []byte{0xff, 0xd8, 0xff, 0xd9}))
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("video output status = %d, want %d", recorder.Code, http.StatusBadRequest)
	}

	for _, tt := range []struct {
		name, filename string
		content        []byte
	}{
		{"video extension", "clip.mp4", []byte("video bytes")},
		{"video disguised as image", "clip.png", []byte("\x00\x00\x00\x18ftypmp42")},
		{"mismatched image extension", "clip.png", []byte{0xff, 0xd8, 0xff, 0xd9}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			HandleConvert(recorder, conversionRequest(t, "jpg", tt.filename, tt.content))
			if recorder.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want %d: %s", recorder.Code, http.StatusBadRequest, recorder.Body.String())
			}
		})
	}
}

func conversionRequest(t *testing.T, format, filename string, content []byte) *http.Request {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	if err := writer.WriteField("format", format); err != nil {
		t.Fatal(err)
	}
	part, err := writer.CreateFormFile("file", filename)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(content); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/convert", &body)
	request.Header.Set("Content-Type", writer.FormDataContentType())
	return request
}

func installFakeFFmpeg(t *testing.T, body string) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "ffmpeg")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func TestHandleFormatInfoRejectsUnknownFormat(t *testing.T) {
	recorder := httptest.NewRecorder()
	HandleFormatInfo(recorder, httptest.NewRequest(http.MethodGet, "/formatinfo?format=exe", nil))
	if recorder.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want %d", recorder.Code, http.StatusBadRequest)
	}
}

func TestHandleDownload(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.Mkdir(outputDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outputDir, "converted.png"), []byte("converted data"), 0o644); err != nil {
		t.Fatal(err)
	}

	t.Run("serves an existing file", func(t *testing.T) {
		recorder := httptest.NewRecorder()
		HandleDownload(recorder, httptest.NewRequest(http.MethodGet, "/download/converted.png", nil))
		response := recorder.Result()
		defer response.Body.Close()

		if response.StatusCode != http.StatusOK {
			t.Fatalf("status = %d, want %d", response.StatusCode, http.StatusOK)
		}
		if got := response.Header.Get("Content-Disposition"); got != `attachment; filename="converted.png"` {
			t.Errorf("Content-Disposition = %q", got)
		}
		body, _ := io.ReadAll(response.Body)
		if string(body) != "converted data" {
			t.Errorf("body = %q", body)
		}
	})

	t.Run("returns not found for a missing file", func(t *testing.T) {
		recorder := httptest.NewRecorder()
		HandleDownload(recorder, httptest.NewRequest(http.MethodGet, "/download/missing.png", nil))
		if recorder.Code != http.StatusNotFound {
			t.Errorf("status = %d, want %d", recorder.Code, http.StatusNotFound)
		}
	})

	t.Run("does not serve a file outside the output directory", func(t *testing.T) {
		if err := os.WriteFile("secret.txt", []byte("secret"), 0o644); err != nil {
			t.Fatal(err)
		}
		recorder := httptest.NewRecorder()
		request := &http.Request{URL: &url.URL{Path: "/download/../secret.txt"}}
		HandleDownload(recorder, request)
		if recorder.Code != http.StatusNotFound {
			t.Errorf("status = %d, want %d", recorder.Code, http.StatusNotFound)
		}
	})
}
