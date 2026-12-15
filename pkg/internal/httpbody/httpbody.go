// Package httpbody reads HTTP response bodies with size limits.
package httpbody

import (
	"fmt"
	"io"
)

// SnippetLimit caps how much of an error body is kept for error messages.
const SnippetLimit = 4 << 10 // 4 KiB

// ReadLimited reads r, failing if it holds more than limit bytes.
func ReadLimited(r io.Reader, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("body exceeds %s limit", formatSize(limit))
	}
	return data, nil
}

// Snippet returns up to SnippetLimit bytes of r for use in an error message.
func Snippet(r io.Reader) string {
	data, _ := io.ReadAll(io.LimitReader(r, SnippetLimit+1))
	if len(data) > SnippetLimit {
		return string(data[:SnippetLimit]) + "…(truncated)"
	}
	return string(data)
}

func formatSize(n int64) string {
	if n >= 1<<20 && n%(1<<20) == 0 { // 1<<20 = 1 MiB; whole MiB only
		return fmt.Sprintf("%d MiB", n>>20) // bytes ÷ 1 MiB
	}
	return fmt.Sprintf("%d byte", n)
}
