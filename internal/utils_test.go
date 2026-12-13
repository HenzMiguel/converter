package internal_test

import (
	"converter/internal"
	"testing"
)

func TestOnlyDigits(t *testing.T) {
	tests := []struct {
		in       string
		expected bool
	}{
		{"abcd", false},
		{"1abcd", false},
		{"abcd1", false},
		{"123", true},
		{"ab1cd", false},
		{"", false},
	}

	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			out := internal.OnlyDigits(tt.in)
			if out != tt.expected {
				t.Errorf("Expected %v got %v", tt.expected, out)
			}
		})
	}
}
