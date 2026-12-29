package util

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"go.lsp.dev/protocol"
)

func TestPositionToIndex(t *testing.T) {
	content := []byte("first\r\n\nthird\nlast")

	testCases := []struct {
		desc     string
		position protocol.Position
		expected int
	}{
		{"start of document", protocol.Position{Line: 0, Character: 0}, 0},
		{"within the first line", protocol.Position{Line: 0, Character: 3}, 3},
		{"empty line after CRLF", protocol.Position{Line: 1, Character: 0}, 7},
		{"within a later line", protocol.Position{Line: 2, Character: 2}, 10},
		{"end of document without trailing newline", protocol.Position{Line: 3, Character: 4}, len(content)},
		{"line after the end stays on the last line", protocol.Position{Line: 5, Character: 0}, 14},
	}

	for _, tC := range testCases {
		t.Run(tC.desc, func(t *testing.T) {
			assert.Equal(t, tC.expected, PositionToIndex(tC.position, content))
		})
	}
}
