package gitrepo

import (
	"context"
	"errors"
	"strings"
	"testing"
)

var who = Identity{Name: "test", Email: "test@example.com"}

func TestCommitCompareAndSwap(t *testing.T) {
	ctx := context.Background()
	r, err := Init(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	c1, err := r.Commit(ctx, "", []Change{{Path: "a/x.md", Content: []byte("one\n")}}, who, "first")
	if err != nil {
		t.Fatal(err)
	}
	c2, err := r.Commit(ctx, c1, []Change{{Path: "a/x.md", Delete: true}, {Path: "b/x.md", Content: []byte("two\n")}}, who, "move")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Commit(ctx, c1, []Change{{Path: "c.md", Content: []byte("stale\n")}}, who, "stale"); !errors.Is(err, ErrRefMoved) {
		t.Fatalf("stale parent: got %v", err)
	}
	if head, _ := r.Head(ctx); head != c2 {
		t.Fatalf("head %s, want %s", head, c2)
	}
	files, _ := r.Files(ctx, c2)
	if strings.Join(files, ",") != "b/x.md" {
		t.Fatalf("files %v", files)
	}
	diff, _ := r.Diff(ctx, c1, c2)
	if len(diff) != 2 {
		t.Fatalf("diff %v", diff)
	}
	if _, ok, _ := r.ReadFile(ctx, c2, "a/x.md"); ok {
		t.Fatal("deleted file still readable")
	}
	paths, _ := r.GrepFiles(ctx, c2, "two")
	if len(paths) != 1 || paths[0] != "b/x.md" {
		t.Fatalf("grep %v", paths)
	}
}

func TestMergeFile(t *testing.T) {
	ctx := context.Background()
	r, err := Init(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	base := []byte("a\nb\nc\nd\ne\n")
	out, n, err := r.MergeFile(ctx, []byte("A\nb\nc\nd\ne\n"), base, []byte("a\nb\nc\nd\nE\n"))
	if err != nil || n != 0 || string(out) != "A\nb\nc\nd\nE\n" {
		t.Fatalf("clean merge: %q %d %v", out, n, err)
	}
	_, n, err = r.MergeFile(ctx, []byte("X\nb\nc\nd\ne\n"), base, []byte("Y\nb\nc\nd\ne\n"))
	if err != nil || n != 1 {
		t.Fatalf("conflict: %d %v", n, err)
	}
}

func TestRelativePath(t *testing.T) {
	ctx := context.Background()
	t.Chdir(t.TempDir())
	r, err := Init(ctx, "data/main.git")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Head(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := Open("data/main.git").Head(ctx); err != nil {
		t.Fatal(err)
	}
}
