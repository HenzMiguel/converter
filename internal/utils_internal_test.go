package internal

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"testing"
)

func TestOnlyDigits(t *testing.T) {
	tests := map[string]struct {
		input string
		want  bool
	}{
		"empty":          {"", false},
		"digits":         {"8080", true},
		"letters":        {"80ab", false},
		"space":          {"80 80", false},
		"signed":         {"-8080", false},
		"decimal":        {"80.80", false},
		"unicode digits": {"１２３", false},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			if got := OnlyDigits(tt.input); got != tt.want {
				t.Fatalf("OnlyDigits(%q) = %v, want %v", tt.input, got, tt.want)
			}
		})
	}
}

func TestRandomID(t *testing.T) {
	first, err := randomID()
	if err != nil {
		t.Fatalf("randomID() returned an error: %v", err)
	}
	second, err := randomID()
	if err != nil {
		t.Fatalf("randomID() returned an error: %v", err)
	}

	if !regexp.MustCompile(`^[0-9a-f]{32}$`).MatchString(first) {
		t.Errorf("randomID() = %q, want 32 lowercase hexadecimal characters", first)
	}
	if first == second {
		t.Error("two random IDs must not be equal")
	}
}

func TestWikipediaURL(t *testing.T) {
	if got, want := wikipediaURL("Portable Network Graphics"), "https://pt.wikipedia.org/wiki/Portable_Network_Graphics"; got != want {
		t.Errorf("wikipediaURL() = %q, want %q", got, want)
	}
}

func TestJSONResponses(t *testing.T) {
	t.Run("writes a conversion error", func(t *testing.T) {
		recorder := httptest.NewRecorder()
		respondConvertError(recorder, http.StatusBadRequest, "invalid input")
		if recorder.Code != http.StatusBadRequest {
			t.Errorf("status = %d, want %d", recorder.Code, http.StatusBadRequest)
		}
		if got := recorder.Header().Get("Content-Type"); got != "application/json; charset=utf-8" {
			t.Errorf("Content-Type = %q", got)
		}
		var result convertResult
		if err := json.NewDecoder(recorder.Body).Decode(&result); err != nil {
			t.Fatal(err)
		}
		if result.Error != "invalid input" {
			t.Errorf("error = %q", result.Error)
		}
	})

	t.Run("writes arbitrary JSON", func(t *testing.T) {
		recorder := httptest.NewRecorder()
		writeJSON(recorder, map[string]string{"status": "ok"})
		if got := recorder.Body.String(); got != "{\"status\":\"ok\"}\n" {
			t.Errorf("body = %q", got)
		}
	})
}

func TestSortedFormatOptions(t *testing.T) {
	options := sortedFormatOptions()
	if len(options) != len(allowedFormats) {
		t.Fatalf("got %d options, want %d", len(options), len(allowedFormats))
	}

	values := make([]string, len(options))
	for i, option := range options {
		values[i] = option.Value
		meta, ok := allowedFormats[option.Value]
		if !ok || option.Category != meta.Category {
			t.Errorf("invalid option: %#v", option)
		}
	}
	if !slices.IsSorted(values) {
		t.Errorf("format options are not sorted: %v", values)
	}
}
