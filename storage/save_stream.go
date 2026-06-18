package storage

import (
	"bytes"
	"io"
	"net/http"
	"path"
	"time"
)

func resolveObjectPath(options SaveOptions) (string, error) {
	now := options.Now
	if now.IsZero() {
		now = time.Now()
	}

	objectPath := options.Filename
	var err error
	if objectPath == "" {
		originalName := options.OriginalName
		if originalName == "" {
			originalName = options.Filename
		}
		objectPath, err = makeObjectPath(now, options.UID, originalName)
		if err != nil {
			return "", err
		}
	}
	if options.Dir != "" {
		objectPath = path.Join(options.Dir, objectPath)
	}
	return cleanObjectPath(objectPath)
}

func readerWithSniffedContentType(reader io.Reader, contentType string) (io.Reader, string, int64, error) {
	prefix := make([]byte, 512)
	n, err := io.ReadFull(reader, prefix)
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		return nil, "", 0, err
	}
	prefix = prefix[:n]
	if contentType == "" {
		contentType = http.DetectContentType(prefix)
	}
	return io.MultiReader(bytes.NewReader(prefix), reader), contentType, int64(n), nil
}

type countingReader struct {
	reader io.Reader
	n      int64
}

func (reader *countingReader) Read(p []byte) (int, error) {
	n, err := reader.reader.Read(p)
	reader.n += int64(n)
	return n, err
}
