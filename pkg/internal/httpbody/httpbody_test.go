package httpbody

import (
	"strings"
	"testing"
)

func TestReadLimited(t *testing.T) {
	data, err := ReadLimited(strings.NewReader("12345"), 5)
	if err != nil || string(data) != "12345" {
		t.Fatalf("at limit: got %q, %v", data, err)
	}
	if _, err := ReadLimited(strings.NewReader("123456"), 5); err == nil || !strings.Contains(err.Error(), "exceeds 5 byte limit") {
		t.Fatalf("over limit: expected size error, got %v", err)
	}
	if _, err := ReadLimited(strings.NewReader(strings.Repeat("x", 2<<20+1)), 2<<20); err == nil || !strings.Contains(err.Error(), "2 MiB") { // 2 MiB
		t.Fatalf("expected MiB in error, got %v", err)
	}
}

func TestSnippet(t *testing.T) {
	short := strings.Repeat("a", 2<<10) // 2 KiB
	if got := Snippet(strings.NewReader(short)); got != short {
		t.Errorf("short body was altered: len %d", len(got))
	}
	got := Snippet(strings.NewReader(strings.Repeat("b", 10<<10))) // 10 KiB
	if !strings.HasSuffix(got, "…(truncated)") || len(got) != SnippetLimit+len("…(truncated)") {
		t.Errorf("long body not truncated correctly: len %d", len(got))
	}
}
