package serra

import (
	"bytes"
	"testing"
)

func TestPrintLine(t *testing.T) {
	tests := []struct {
		format string
		args   []any
		want   string
	}{
		{"hello %s", []any{"world"}, "> hello world\n"},
		{"trailing newlines\n\n", nil, "> trailing newlines\n"},
		{"%d%%", []any{50}, "> 50%\n"},
		{"", nil, "> \n"},
	}
	for _, tt := range tests {
		var b bytes.Buffer
		printLine(&b, ">", tt.format, tt.args...)
		if b.String() != tt.want {
			t.Errorf("printLine(%q) = %q, want %q", tt.format, b.String(), tt.want)
		}
	}
}

func TestStatusLineStreams(t *testing.T) {
	tests := []struct {
		name             string
		fn               func(string, ...any)
		wantOut, wantErr string
	}{
		{"success", printSuccess, "✓ done 1\n", ""},
		{"info", printInfo, "› done 1\n", ""},
		{"warn", printWarn, "", "! done 1\n"},
		{"error", printError, "", "✗ done 1\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out, errOut := captureOutput(t, func() { tt.fn("done %d", 1) })
			if out != tt.wantOut || errOut != tt.wantErr {
				t.Errorf("stdout=%q stderr=%q, want stdout=%q stderr=%q", out, errOut, tt.wantOut, tt.wantErr)
			}
		})
	}
}

func TestFatal(t *testing.T) {
	orig := exit
	defer func() { exit = orig }()
	var code int
	exit = func(c int) { code = c }

	_, stderr := captureOutput(t, func() { fatal("boom %s", "now") })
	if code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}
	if stderr != "✗ boom now\n" {
		t.Errorf("stderr = %q", stderr)
	}

	// expectFatal sees it as well.
	if got := expectFatal(t, func() { fatal("again") }); got != "✗ again\n" {
		t.Errorf("expectFatal stderr = %q", got)
	}
}
