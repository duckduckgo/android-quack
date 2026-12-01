package protocol

import (
	"bufio"
	"errors"
	"fmt"
	"io"
)

// Limit a malformed peer's single frame without capping the full catalog to a
// socket buffer. This bound is transport policy, not a domain catalog limit.
const maxFrameBytes = 4 * 1024 * 1024

// ReadFrame reads one newline-terminated frame without its final newline. The
// 4 MiB limit includes the newline. A preceding carriage return is retained.
// Returned bytes belong to the caller and survive the next read.
// An incomplete frame returns an error wrapping io.EOF, including when no bytes
// were read. It neither closes the reader nor interrupts a blocked read; the
// caller owns transport cancellation.
func ReadFrame(reader *bufio.Reader) ([]byte, error) {
	var frame []byte
	for {
		fragment, err := reader.ReadSlice('\n')
		if len(frame)+len(fragment) > maxFrameBytes {
			return nil, errors.New("protocol frame exceeds 4 MiB")
		}
		frame = append(frame, fragment...)
		if err == nil {
			return frame[:len(frame)-1], nil
		}
		if err != bufio.ErrBufferFull {
			if err == io.EOF {
				return nil, fmt.Errorf("app closed before a complete protocol frame: %w", err)
			}
			return nil, err
		}
	}
}
