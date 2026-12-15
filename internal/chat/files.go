package chat

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"
)

type LocalFileStore struct {
	root        string
	maxFileSize int64
}

func NewLocalFileStore(root string, maxFileSize int64) (*LocalFileStore, error) {
	if strings.TrimSpace(root) == "" || maxFileSize <= 0 {
		return nil, ErrValidation
	}
	if err := os.MkdirAll(root, 0o700); err != nil {
		return nil, err
	}
	return &LocalFileStore{root: root, maxFileSize: maxFileSize}, nil
}

func sanitizeFilename(name string) string {
	name = strings.ReplaceAll(name, "\\", "/")
	name = filepath.Base(name)
	var b strings.Builder
	for _, r := range name {
		if r < 0x20 || r == 0x7f || unicode.IsControl(r) {
			continue
		}
		b.WriteRune(r)
	}
	name = strings.TrimSpace(b.String())
	name = strings.Trim(name, ".")
	if name == "" {
		name = "file"
	}
	runes := []rune(name)
	if len(runes) > 200 {
		name = string(runes[:200])
	}
	return name
}

func detectMIME(head []byte) string {
	if len(head) >= 3 && head[0] == 0xff && head[1] == 0xd8 && head[2] == 0xff {
		return "image/jpeg"
	}
	if len(head) >= 8 && string(head[:8]) == "\x89PNG\r\n\x1a\n" {
		return "image/png"
	}
	if len(head) >= 6 && (string(head[:6]) == "GIF87a" || string(head[:6]) == "GIF89a") {
		return "image/gif"
	}
	if len(head) >= 12 && string(head[:4]) == "RIFF" && string(head[8:12]) == "WEBP" {
		return "image/webp"
	}
	return http.DetectContentType(head)
}

func isInlineMIME(mime string) bool {
	switch mime {
	case "image/jpeg", "image/png", "image/gif", "image/webp":
		return true
	}
	return false
}

func validStorageKey(key string) bool {
	if len(key) != 32 {
		return false
	}
	_, err := hex.DecodeString(key)
	return err == nil
}

func newStorageKey() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func (s *LocalFileStore) Save(ctx context.Context, ownerID int64, filename string, input io.Reader) (Attachment, error) {
	if err := ctx.Err(); err != nil {
		return Attachment{}, err
	}
	tmp, err := os.CreateTemp(s.root, ".upload-*")
	if err != nil {
		return Attachment{}, err
	}
	tmpName := tmp.Name()
	success := false
	defer func() {
		if !success {
			_ = tmp.Close()
			_ = os.Remove(tmpName)
		}
	}()

	hasher := sha256.New()
	written, err := io.Copy(io.MultiWriter(tmp, hasher), io.LimitReader(input, s.maxFileSize+1))
	if err != nil {
		return Attachment{}, err
	}
	if written > s.maxFileSize {
		return Attachment{}, ErrValidation
	}
	if _, err := tmp.Seek(0, io.SeekStart); err != nil {
		return Attachment{}, err
	}
	head := make([]byte, 512)
	n, err := io.ReadFull(tmp, head)
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		return Attachment{}, err
	}
	head = head[:n]
	if err := tmp.Close(); err != nil {
		return Attachment{}, err
	}
	mime := detectMIME(head)
	key, err := newStorageKey()
	if err != nil {
		return Attachment{}, err
	}
	finalPath := filepath.Join(s.root, key)
	if err := os.Rename(tmpName, finalPath); err != nil {
		return Attachment{}, err
	}
	success = true
	return Attachment{
		OwnerID: ownerID, StorageKey: key, Name: sanitizeFilename(filename),
		MIME: mime, Size: written, SHA256: hex.EncodeToString(hasher.Sum(nil)),
		Inline: isInlineMIME(mime), CreatedAt: time.Now().UTC(),
	}, nil
}

func (s *LocalFileStore) Open(ctx context.Context, storageKey string) (io.ReadCloser, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !validStorageKey(storageKey) {
		return nil, os.ErrNotExist
	}
	return os.Open(filepath.Join(s.root, storageKey))
}

func (s *LocalFileStore) Delete(ctx context.Context, storageKey string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !validStorageKey(storageKey) {
		return os.ErrNotExist
	}
	return os.Remove(filepath.Join(s.root, storageKey))
}

func (s *LocalFileStore) Cleanup(ctx context.Context) error {
	entries, err := os.ReadDir(s.root)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !entry.IsDir() && strings.HasPrefix(entry.Name(), ".upload-") {
			_ = os.Remove(filepath.Join(s.root, entry.Name()))
		}
	}
	return nil
}
