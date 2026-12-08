// Package files keeps the bytes of attachments in a local directory or an S3
// bucket and decides which uploads are allowed.
package files

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

var ErrNotFound = errors.New("file not found")

// Blobs is where attachment bytes live. Keys are "<space_id>/<file id>".
type Blobs interface {
	Put(ctx context.Context, key string, r io.Reader, size int64, mime string) error
	Get(ctx context.Context, key string) (io.ReadSeekCloser, error)
	Delete(ctx context.Context, key string) error
}

func Key(space int64, id string) string { return fmt.Sprintf("%d/%s", space, id) }

// NewID returns a random UUID (version 4).
func NewID() string {
	var b [16]byte
	rand.Read(b[:])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

var refRe = regexp.MustCompile(`/files/([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})`)

// Refs returns the ids of files a page body links to, each once.
func Refs(body string) []string {
	var ids []string
	seen := map[string]bool{}
	for _, m := range refRe.FindAllStringSubmatch(body, -1) {
		if !seen[m[1]] {
			seen[m[1]] = true
			ids = append(ids, m[1])
		}
	}
	return ids
}

// Unlink takes every image and link of file id out of a page body. The text
// of a link goes with it, as when the file is removed in the editor.
func Unlink(body, id string) string {
	re := regexp.MustCompile(`!?\[(?:\\.|[^\]\\])*\]\(/files/` + regexp.QuoteMeta(id) + `(?:#[^)\s]*)?(?:\s+"(?:\\.|[^"\\])*")?\)`)
	return re.ReplaceAllString(body, "")
}

// S3 is any S3-compatible storage: AWS, a hosted one or one next to the app.
type S3 struct {
	c      *minio.Client
	bucket string
	host   string
}

// NewS3 prepares a client for rawURL (http://host:port or https://host)
// without connecting.
func NewS3(rawURL, access, secret, bucket, region string) (*S3, error) {
	u, err := url.Parse(rawURL)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || strings.Trim(u.Path, "/") != "" {
		return nil, fmt.Errorf("the S3 address must look like https://host or http://host:port, got %q", rawURL)
	}
	if bucket == "" {
		return nil, errors.New("the bucket is missing")
	}
	c, err := minio.New(u.Host, &minio.Options{
		Creds:  credentials.NewStaticV4(access, secret, ""),
		Secure: u.Scheme == "https",
		Region: region,
	})
	if err != nil {
		return nil, err
	}
	return &S3{c: c, bucket: bucket, host: u.Host}, nil
}

// OpenS3 connects to the S3 of the server and creates the bucket if it is
// missing.
func OpenS3(ctx context.Context, rawURL, access, secret, bucket, region string) (*S3, error) {
	s, err := NewS3(rawURL, access, secret, bucket, region)
	if err != nil {
		return nil, err
	}
	ok, err := s.c.BucketExists(ctx, bucket)
	if err != nil {
		return nil, fmt.Errorf("S3 at %s: %w", s.host, err)
	}
	if !ok {
		if err := s.c.MakeBucket(ctx, bucket, minio.MakeBucketOptions{Region: region}); err != nil {
			return nil, fmt.Errorf("create bucket %s: %w", bucket, err)
		}
	}
	return s, nil
}

func (s *S3) Put(ctx context.Context, key string, r io.Reader, size int64, mime string) error {
	_, err := s.c.PutObject(ctx, s.bucket, key, r, size, minio.PutObjectOptions{ContentType: mime})
	return err
}

func (s *S3) Get(ctx context.Context, key string) (io.ReadSeekCloser, error) {
	obj, err := s.c.GetObject(ctx, s.bucket, key, minio.GetObjectOptions{})
	if err != nil {
		return nil, err
	}
	// GetObject does not reach the server until the object is used.
	if _, err := obj.Stat(); err != nil {
		obj.Close()
		if minio.ToErrorResponse(err).Code == "NoSuchKey" {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return obj, nil
}

func (s *S3) Delete(ctx context.Context, key string) error {
	return s.c.RemoveObject(ctx, s.bucket, key, minio.RemoveObjectOptions{})
}

// Dir keeps blobs as files in a directory: the built-in storage.
type Dir string

func (d Dir) path(key string) string { return filepath.Join(string(d), filepath.FromSlash(key)) }

// Put writes to a temporary file first, so a file is never seen half written.
func (d Dir) Put(_ context.Context, key string, r io.Reader, _ int64, _ string) error {
	p := d.path(key)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(p), ".put-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err := io.Copy(f, r); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), p)
}

func (d Dir) Get(_ context.Context, key string) (io.ReadSeekCloser, error) {
	f, err := os.Open(d.path(key))
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrNotFound
	}
	return f, err
}

func (d Dir) Delete(_ context.Context, key string) error {
	err := os.Remove(d.path(key))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// Check writes, reads and deletes a small object, which is all the wiki
// needs from a storage.
func Check(ctx context.Context, b Blobs) error {
	key := "nitka-check/" + NewID()
	body := []byte("nitka")
	if err := b.Put(ctx, key, bytes.NewReader(body), int64(len(body)), "text/plain"); err != nil {
		return fmt.Errorf("cannot write: %w", err)
	}
	r, err := b.Get(ctx, key)
	if err != nil {
		return fmt.Errorf("cannot read: %w", err)
	}
	got, err := io.ReadAll(r)
	r.Close()
	if err != nil || !bytes.Equal(got, body) {
		return fmt.Errorf("cannot read back what was written: %v", err)
	}
	if err := b.Delete(ctx, key); err != nil {
		return fmt.Errorf("cannot delete: %w", err)
	}
	return nil
}

// Copy copies one blob; a blob that is gone meanwhile is skipped.
func Copy(ctx context.Context, from, to Blobs, o Object) error {
	r, err := from.Get(ctx, o.Key)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	defer r.Close()
	return to.Put(ctx, o.Key, r, o.Size, o.Mime)
}

type Object struct {
	Key  string
	Mime string
	Size int64
}

// Live is the storage in use. While files move to another one it notes
// every blob written, so the last pass of the move copies those too.
type Live struct {
	mu     sync.RWMutex
	active Blobs
	target Blobs

	wmu     sync.Mutex
	written map[string]Object
}

func NewLive(b Blobs) *Live { return &Live{active: b} }

func (l *Live) Put(ctx context.Context, key string, r io.Reader, size int64, mime string) error {
	l.mu.RLock()
	defer l.mu.RUnlock()
	if err := l.active.Put(ctx, key, r, size, mime); err != nil {
		return err
	}
	if l.target != nil {
		l.wmu.Lock()
		l.written[key] = Object{Key: key, Mime: mime, Size: size}
		l.wmu.Unlock()
	}
	return nil
}

func (l *Live) Get(ctx context.Context, key string) (io.ReadSeekCloser, error) {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return l.active.Get(ctx, key)
}

// Delete also removes a copy already made by a move under way.
func (l *Live) Delete(ctx context.Context, key string) error {
	l.mu.RLock()
	defer l.mu.RUnlock()
	if l.target != nil {
		l.wmu.Lock()
		delete(l.written, key)
		l.wmu.Unlock()
		l.target.Delete(ctx, key)
	}
	return l.active.Delete(ctx, key)
}

// Set replaces the storage in use.
func (l *Live) Set(b Blobs) {
	l.mu.Lock()
	l.active, l.target = b, nil
	l.mu.Unlock()
}

// BeginMove starts noting writes for a move to target.
func (l *Live) BeginMove(target Blobs) {
	l.mu.Lock()
	l.target, l.written = target, map[string]Object{}
	l.mu.Unlock()
}

// Active returns the storage in use.
func (l *Live) Active() Blobs {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return l.active
}

// FinishMove holds writes, lets last copy what was written since the move
// began and, if that worked, makes the target the storage in use.
func (l *Live) FinishMove(last func(written []Object) error) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.target == nil {
		return errors.New("files: no move under way")
	}
	objs := make([]Object, 0, len(l.written))
	for _, o := range l.written {
		objs = append(objs, o)
	}
	if err := last(objs); err != nil {
		return err
	}
	l.active, l.target = l.target, nil
	return nil
}

// EndMove stops noting writes without switching.
func (l *Live) EndMove() {
	l.mu.Lock()
	l.target = nil
	l.mu.Unlock()
}

// CleanName keeps a file name readable but harmless: no path, no control or
// reserved characters, no leading dots, at most 120 characters.
func CleanName(name string) string {
	name = filepath.Base(strings.ReplaceAll(name, `\`, "/"))
	name = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || strings.ContainsRune(`/\:*?"<>|`, r) {
			return -1
		}
		return r
	}, name)
	name = strings.TrimLeft(strings.TrimSpace(name), ".")
	if r := []rune(name); len(r) > 120 {
		ext := filepath.Ext(name)
		name = string(r[:120-len([]rune(ext))]) + ext
	}
	return name
}
