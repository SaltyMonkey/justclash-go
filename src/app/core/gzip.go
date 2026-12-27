package core

import (
	"compress/gzip"
	"errors"
	"fmt"
	"io"

	"github.com/SaltyMonkey/justclash-go/src/app/constants/policy"
)

type gzipVerifiedReader struct {
	gz        *gzip.Reader
	remaining int64
}

func newGzipVerifiedReader(gz *gzip.Reader) *gzipVerifiedReader {
	return &gzipVerifiedReader{gz: gz, remaining: policy.MaxCoreBinaryBytes}
}

func (r *gzipVerifiedReader) Read(p []byte) (int, error) {
	// Probe one extra byte. A synthetic EOF would hide both overflow and a bad trailer.
	if int64(len(p)) > r.remaining {
		p = p[:r.remaining+1]
	}
	n, err := r.gz.Read(p)
	if int64(n) > r.remaining {
		return 0, fmt.Errorf("mihomo binary exceeds %d bytes", policy.MaxCoreBinaryBytes)
	}
	r.remaining -= int64(n)
	if errors.Is(err, io.EOF) {
		if closeErr := r.gz.Close(); closeErr != nil {
			return n, fmt.Errorf("verify gzip archive: %w", closeErr)
		}
	}
	return n, err
}
