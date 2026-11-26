//go:build !webassets

package editorweb

import (
	"errors"
	"testing"
)

func TestAssetsWithoutBuildTag(t *testing.T) {
	if _, err := Assets(); !errors.Is(err, ErrNotBuilt) {
		t.Fatalf("默认构建应返回 ErrNotBuilt，实际 %v", err)
	}
}
