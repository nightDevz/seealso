package media

import (
	"bytes"
	"context"
	"io"
	"strings"
	"testing"
)

func TestPointerRoundTrip(t *testing.T) {
	p := Pointer{OID: strings.Repeat("ab", 32), Size: 1234}
	got, ok := ParsePointer(p.Bytes())
	if !ok || got != p {
		t.Fatalf("ParsePointer(%q) = %+v, %v", p.Bytes(), got, ok)
	}
	for _, bad := range []string{"", "hello", "version https://git-lfs.github.com/spec/v1\noid sha256:zz\nsize 1\n"} {
		if _, ok := ParsePointer([]byte(bad)); ok {
			t.Errorf("ParsePointer(%q) accepted", bad)
		}
	}
}

func TestSpoolAndDisk(t *testing.T) {
	ctx := context.Background()
	data := bytes.Repeat([]byte("video "), 1000)
	sp, err := Spool(bytes.NewReader(data), 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	defer sp.Close()
	if sp.Size != int64(len(data)) || !ValidOID(sp.OID) {
		t.Fatalf("spooled %d bytes, oid %q", sp.Size, sp.OID)
	}
	if _, err := Spool(bytes.NewReader(data), 10); err == nil {
		t.Error("Spool accepted more than the limit")
	}

	d := Disk{Dir: t.TempDir()}
	if err := d.Put(ctx, "ws", sp.OID, sp.Size, bytes.NewReader(data)); err != nil {
		t.Fatal(err)
	}
	if !d.Exists(ctx, "ws", sp.OID) {
		t.Fatal("stored object is missing")
	}
	obj, err := d.Open(ctx, "ws", sp.OID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := obj.Seek(6, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	head := make([]byte, 5)
	if _, err := io.ReadFull(obj, head); err != nil || string(head) != "video" {
		t.Fatalf("read %q, %v after seeking", head, err)
	}
	obj.Close()

	// Content that does not match its id is refused.
	other := strings.Repeat("cd", 32)
	if err := d.Put(ctx, "ws", other, sp.Size, bytes.NewReader(data)); err == nil {
		t.Error("Disk.Put stored content under the wrong id")
	}
	if d.Exists(ctx, "other-ws", sp.OID) {
		t.Error("an object is visible from another workspace")
	}
}
