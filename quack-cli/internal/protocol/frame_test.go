package protocol_test

import (
	"bufio"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/duckduckgo/android-quack/quack-cli/internal/protocol"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestReadFramePreservesBytesAndStopsAtNewline(t *testing.T) {
	reader := bufio.NewReaderSize(strings.NewReader("one\r\ntwo\n"), 16)

	frame, err := protocol.ReadFrame(reader)

	require.NoError(t, err)
	assert.Equal(t, []byte("one\r"), frame)
	next, err := protocol.ReadFrame(reader)
	require.NoError(t, err)
	assert.Equal(t, []byte("two"), next)
}

func TestReadFrameAcceptsLimitIncludingNewline(t *testing.T) {
	text := strings.Repeat("a", 4*1024*1024-1)
	reader := bufio.NewReaderSize(strings.NewReader(text+"\n"), 16)

	frame, err := protocol.ReadFrame(reader)

	require.NoError(t, err)
	assert.Equal(t, []byte(text), frame)
}

func TestReadFrameRejectsAboveLimitIncludingNewline(t *testing.T) {
	text := strings.Repeat("a", 4*1024*1024)
	reader := bufio.NewReaderSize(strings.NewReader(text+"\n"), 16)

	frame, err := protocol.ReadFrame(reader)

	assert.EqualError(t, err, "protocol frame exceeds 4 MiB")
	assert.Nil(t, frame)
}

func TestReadFrameRetainsTypedEOFForIncompleteFrame(t *testing.T) {
	for _, text := range []string{
		"",
		"partial",
	} {
		t.Run(text, func(t *testing.T) {
			reader := bufio.NewReader(strings.NewReader(text))

			frame, err := protocol.ReadFrame(reader)

			assert.ErrorIs(t, err, io.EOF)
			assert.EqualError(t, err, "app closed before a complete protocol frame: EOF")
			assert.Nil(t, frame)
		})
	}
}

func TestReadFrameRetainsReaderFailure(t *testing.T) {
	cause := errors.New("read failed")
	reader := bufio.NewReader(failedReader{
		cause: cause,
	})

	frame, err := protocol.ReadFrame(reader)

	assert.ErrorIs(t, err, cause)
	assert.Nil(t, frame)
}

type failedReader struct {
	cause error
}

func (r failedReader) Read(buffer []byte) (int, error) {
	return 0, r.cause
}
