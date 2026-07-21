package verification

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// FileSender is a test-only delivery adapter. Production startup never selects it.
type FileSender struct {
	path string
	mu   sync.Mutex
}

func NewFileSender(path string) (*FileSender, error) {
	if !filepath.IsAbs(path) || strings.ContainsAny(path, "\r\n") {
		return nil, errors.New("test verification delivery file must be an absolute path")
	}
	return &FileSender{path: path}, nil
}
func (s *FileSender) Send(_ context.Context, account string, purpose Purpose, code, eventID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	file, err := os.OpenFile(s.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("open test verification delivery: %w", err)
	}
	defer file.Close()
	if _, err = fmt.Fprintf(file, "%s|%s|%s|%s\n", account, purpose, code, eventID); err != nil {
		return fmt.Errorf("write test verification delivery: %w", err)
	}
	return nil
}
