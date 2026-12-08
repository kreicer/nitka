package files

import (
	"archive/zip"
	"bytes"
	"context"
	"strings"
	"testing"
)

func TestCleanName(t *testing.T) {
	for in, want := range map[string]string{
		"../../etc/passwd":                "passwd",
		`C:\Users\me\Отчёт.pdf`:           "Отчёт.pdf",
		".hidden.png":                     "hidden.png",
		"a:b*c?.txt":                      "abc.txt",
		"line\nbreak.md":                  "linebreak.md",
		strings.Repeat("я", 200) + ".pdf": strings.Repeat("я", 116) + ".pdf",
	} {
		if got := CleanName(in); got != want {
			t.Errorf("CleanName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestOpenDocumentSignature(t *testing.T) {
	odt := func(mime string) []byte {
		var b bytes.Buffer
		z := zip.NewWriter(&b)
		w, _ := z.CreateHeader(&zip.FileHeader{Name: "mimetype", Method: zip.Store})
		w.Write([]byte(mime))
		z.Close()
		return b.Bytes()
	}
	typ, _ := TypeOf("plan.odt")
	if data := odt("application/vnd.oasis.opendocument.text"); typ.Check(bytes.NewReader(data), int64(len(data))) != nil {
		t.Fatal("a real .odt is rejected")
	}
	if data := odt("application/vnd.oasis.opendocument.spreadsheet"); typ.Check(bytes.NewReader(data), int64(len(data))) == nil {
		t.Fatal("a spreadsheet passes as .odt")
	}
}

func TestRefs(t *testing.T) {
	id := NewID()
	body := "![a](/files/" + id + ") and [b](/files/" + id + ") and /files/not-an-id"
	if got := Refs(body); len(got) != 1 || got[0] != id {
		t.Fatalf("Refs = %v", got)
	}
}

func TestUnlink(t *testing.T) {
	const a, b = "0b6f2c9e-1d7a-4c3e-9f1a-2b3c4d5e6f70", "1b6f2c9e-1d7a-4c3e-9f1a-2b3c4d5e6f70"
	body := "x ![ф\\]о](/files/" + a + "#w=50) [отчёт.pdf](/files/" + a + ` "t") [b](/files/` + b + ") y"
	if got := Unlink(body, a); got != "x   [b](/files/"+b+") y" {
		t.Fatalf("%q", got)
	}
}

func TestLiveMoveCopiesWhatWasWrittenMeanwhile(t *testing.T) {
	ctx := context.Background()
	from, to := Dir(t.TempDir()), Dir(t.TempDir())
	l := NewLive(from)
	l.BeginMove(to)
	if err := l.Put(ctx, "1/a", strings.NewReader("a"), 1, "text/plain"); err != nil {
		t.Fatal(err)
	}
	l.Put(ctx, "1/b", strings.NewReader("b"), 1, "text/plain")
	l.Delete(ctx, "1/b")
	err := l.FinishMove(func(written []Object) error {
		if len(written) != 1 || written[0].Key != "1/a" {
			t.Fatalf("written %v", written)
		}
		return Copy(ctx, from, to, written[0])
	})
	if err != nil {
		t.Fatal(err)
	}
	if l.Active() != Blobs(to) {
		t.Fatal("did not switch")
	}
	r, err := l.Get(ctx, "1/a")
	if err != nil {
		t.Fatal(err)
	}
	r.Close()
	if err := Check(ctx, to); err != nil {
		t.Fatal(err)
	}
}
