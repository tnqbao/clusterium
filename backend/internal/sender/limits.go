package sender

import (
	"context"
	"errors"
	"io"
	"os"
	"time"

	v1 "github.com/tnqbao/clusterium/api/proto/v1"
)

// readBoundedFile follows projected-volume symlinks but only reads regular
// files and never allocates more than the configured size plus one byte.
func readBoundedFile(path string, maxBytes int64) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > maxBytes {
		return nil, errors.New("sender: invalid credential file size or type")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err = f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > maxBytes {
		return nil, errors.New("sender: invalid opened credential file")
	}
	body, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(body)) > maxBytes {
		return nil, errors.New("sender: credential file exceeds limit")
	}
	return body, nil
}

type batchStream interface{ Send(*v1.Batch) error }

// gRPC Send can block on HTTP/2 flow control. Cancel the stream if the send
// deadline expires, not just when waiting for an acknowledgement.
func sendWithDeadline(stream batchStream, batch *v1.Batch, cancel context.CancelFunc, timeout time.Duration) error {
	timer := time.AfterFunc(timeout, cancel)
	err := stream.Send(batch)
	if !timer.Stop() {
		return context.DeadlineExceeded
	}
	return err
}
