package restic

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func TestDownloadChecksChecksum(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("not restic"))
	}))
	defer server.Close()
	if _, err := download(context.Background(), server.URL, checksums["amd64"]); err == nil || !strings.Contains(err.Error(), "checksum") {
		t.Errorf("got %v", err)
	}
}

func TestLineWriter(t *testing.T) {
	var lines []string
	w := &lineWriter{onLine: func(line []byte) { lines = append(lines, string(line)) }}
	for _, part := range []string{"a", "b\nc\n", "", "d"} {
		if _, err := w.Write([]byte(part)); err != nil {
			t.Fatal(err)
		}
	}
	w.flush()
	if want := []string{"ab", "c", "d"}; !reflect.DeepEqual(lines, want) {
		t.Errorf("got %q", lines)
	}
}

func TestReadableError(t *testing.T) {
	got := readableError(`{"message_type":"exit_error","code":1,"message":"Fatal: no space"}` + "\nplain text\n\n")
	if got != "Fatal: no space\nplain text" {
		t.Errorf("got %q", got)
	}
}

func TestTailKeepsTheEnd(t *testing.T) {
	var out tail
	_, _ = out.Write([]byte(strings.Repeat("x", 10000)))
	_, _ = out.Write([]byte("the end"))
	if s := out.String(); len(s) > 5000 || !strings.HasSuffix(s, "xthe end") {
		t.Errorf("got %d bytes", len(s))
	}
}

func TestEscapePattern(t *testing.T) {
	if got := escapePattern(`/a[1]/b*?`); got != `/a\[1]/b\*\?` {
		t.Errorf("got %s", got)
	}
}
