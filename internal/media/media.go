// Package media keeps large files (videos, big images, recordings) outside
// git. Git holds a small pointer file in the Git LFS format in their place,
// so the repository stays small, local clones work with `git lfs`, and the
// file's history is still the pointer's history.
//
// Objects are addressed by the SHA-256 of their content and kept per
// workspace, in S3 (or anything that speaks its API) or in a folder on disk.
package media

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

var ErrNotFound = errors.New("media object not found")

// Object is a stored file opened for reading. It can seek, so it can be
// served with HTTP range requests (which video players use).
type Object interface {
	io.ReadSeekCloser
}

// Store keeps objects for workspaces.
type Store interface {
	// Put stores size bytes from r under oid, which must be their SHA-256.
	Put(ctx context.Context, workspace, oid string, size int64, r io.Reader) error
	Open(ctx context.Context, workspace, oid string) (Object, error)
	Exists(ctx context.Context, workspace, oid string) bool
	// Name says where objects go, for the startup log.
	Name() string
}

var oidRe = regexp.MustCompile(`^[0-9a-f]{64}$`)

// ValidOID reports whether oid looks like a SHA-256 in hex.
func ValidOID(oid string) bool { return oidRe.MatchString(oid) }

// ---- pointer files ----------------------------------------------------------

const lfsVersion = "https://git-lfs.github.com/spec/v1"

// Pointer is what git holds in place of a large file.
type Pointer struct {
	OID  string
	Size int64
}

// Bytes is the pointer file, exactly as Git LFS writes it.
func (p Pointer) Bytes() []byte {
	return []byte(fmt.Sprintf("version %s\noid sha256:%s\nsize %d\n", lfsVersion, p.OID, p.Size))
}

// MaxPointerSize is larger than any pointer file; bigger blobs are never pointers.
const MaxPointerSize = 200

// ParsePointer reads a pointer file. ok is false for anything else.
func ParsePointer(b []byte) (p Pointer, ok bool) {
	if len(b) > MaxPointerSize || !bytes.HasPrefix(b, []byte("version "+lfsVersion+"\n")) {
		return p, false
	}
	for _, line := range strings.Split(string(b), "\n") {
		key, value, _ := strings.Cut(line, " ")
		switch key {
		case "oid":
			p.OID = strings.TrimPrefix(value, "sha256:")
		case "size":
			p.Size, _ = strconv.ParseInt(value, 10, 64)
		}
	}
	return p, ValidOID(p.OID) && p.Size >= 0
}

// ---- receiving uploads ------------------------------------------------------

// Spool copies r to a temporary file while hashing it, so the size and oid
// are known before deciding where the file goes. At most limit bytes are
// read; more is an error. Close the result to delete the file.
func Spool(r io.Reader, limit int64) (*Spooled, error) {
	f, err := os.CreateTemp("", "seealso-upload-")
	if err != nil {
		return nil, err
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h), io.LimitReader(r, limit+1))
	if err == nil && n > limit {
		err = fmt.Errorf("the file is larger than %d MB", limit>>20)
	}
	if err == nil {
		_, err = f.Seek(0, io.SeekStart)
	}
	if err != nil {
		f.Close()
		os.Remove(f.Name())
		return nil, err
	}
	return &Spooled{File: f, Size: n, OID: hex.EncodeToString(h.Sum(nil))}, nil
}

type Spooled struct {
	*os.File
	Size int64
	OID  string
}

func (s *Spooled) Close() error {
	err := s.File.Close()
	os.Remove(s.File.Name())
	return err
}

// ReadAll returns the whole file, for one small enough to go into git.
func (s *Spooled) ReadAll() ([]byte, error) {
	if _, err := s.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	return io.ReadAll(s.File)
}

// ---- on disk ----------------------------------------------------------------

// Disk keeps objects in a folder: <dir>/<workspace>/<aa>/<bb>/<oid>.
type Disk struct{ Dir string }

func (d Disk) Name() string { return "disk (" + d.Dir + ")" }

func (d Disk) path(workspace, oid string) string {
	return filepath.Join(d.Dir, workspace, oid[:2], oid[2:4], oid)
}

func (d Disk) Put(_ context.Context, workspace, oid string, size int64, r io.Reader) error {
	if !ValidOID(oid) {
		return fmt.Errorf("invalid object id %q", oid)
	}
	target := d.path(workspace, oid)
	if _, err := os.Stat(target); err == nil {
		return nil // the same content is already there
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o750); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(target), ".incoming-")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(tmp, h), r)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	if n != size || hex.EncodeToString(h.Sum(nil)) != oid {
		return fmt.Errorf("the content does not match its object id and size")
	}
	return os.Rename(tmp.Name(), target)
}

func (d Disk) Open(_ context.Context, workspace, oid string) (Object, error) {
	if !ValidOID(oid) {
		return nil, ErrNotFound
	}
	f, err := os.Open(d.path(workspace, oid))
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrNotFound
	}
	return f, err
}

func (d Disk) Exists(_ context.Context, workspace, oid string) bool {
	if !ValidOID(oid) {
		return false
	}
	_, err := os.Stat(d.path(workspace, oid))
	return err == nil
}

// ---- in S3 ------------------------------------------------------------------

// S3Config says how to reach an S3-compatible service.
type S3Config struct {
	Endpoint  string // host[:port], for example s3.amazonaws.com or localhost:9000
	Bucket    string
	Region    string
	AccessKey string
	SecretKey string
	Insecure  bool // plain HTTP, for a local MinIO
}

// S3 keeps objects in a bucket under <workspace>/<oid>.
type S3 struct {
	client *minio.Client
	bucket string
}

// NewS3 connects and creates the bucket if it does not exist yet.
func NewS3(ctx context.Context, cfg S3Config) (*S3, error) {
	client, err := minio.New(cfg.Endpoint, &minio.Options{
		Creds:  credentials.NewStaticV4(cfg.AccessKey, cfg.SecretKey, ""),
		Secure: !cfg.Insecure,
		Region: cfg.Region,
	})
	if err != nil {
		return nil, err
	}
	exists, err := client.BucketExists(ctx, cfg.Bucket)
	if err != nil {
		return nil, fmt.Errorf("cannot reach bucket %q at %s: %w", cfg.Bucket, cfg.Endpoint, err)
	}
	if !exists {
		if err := client.MakeBucket(ctx, cfg.Bucket, minio.MakeBucketOptions{Region: cfg.Region}); err != nil {
			return nil, fmt.Errorf("creating bucket %q: %w", cfg.Bucket, err)
		}
	}
	return &S3{client: client, bucket: cfg.Bucket}, nil
}

func (s *S3) Name() string { return "S3 (" + s.client.EndpointURL().Host + "/" + s.bucket + ")" }

func key(workspace, oid string) string { return workspace + "/" + oid }

func (s *S3) Put(ctx context.Context, workspace, oid string, size int64, r io.Reader) error {
	if !ValidOID(oid) {
		return fmt.Errorf("invalid object id %q", oid)
	}
	if s.Exists(ctx, workspace, oid) {
		return nil
	}
	// The content is checked against its id on the way in.
	h := sha256.New()
	_, err := s.client.PutObject(ctx, s.bucket, key(workspace, oid), io.TeeReader(r, h), size,
		minio.PutObjectOptions{ContentType: "application/octet-stream"})
	if err != nil {
		return err
	}
	if hex.EncodeToString(h.Sum(nil)) != oid {
		s.client.RemoveObject(ctx, s.bucket, key(workspace, oid), minio.RemoveObjectOptions{})
		return fmt.Errorf("the content does not match its object id")
	}
	return nil
}

func (s *S3) Open(ctx context.Context, workspace, oid string) (Object, error) {
	if !ValidOID(oid) {
		return nil, ErrNotFound
	}
	obj, err := s.client.GetObject(ctx, s.bucket, key(workspace, oid), minio.GetObjectOptions{})
	if err != nil {
		return nil, err
	}
	if _, err := obj.Stat(); err != nil {
		obj.Close()
		if minio.ToErrorResponse(err).Code == "NoSuchKey" {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return obj, nil
}

func (s *S3) Exists(ctx context.Context, workspace, oid string) bool {
	_, err := s.client.StatObject(ctx, s.bucket, key(workspace, oid), minio.StatObjectOptions{})
	return err == nil
}
