package filesystem

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/bruno-mesquita/Craftkeeper/internal/domain"
)

const id = "ABCDEFGHIJKLMNOPQRSTUVWXYZ"

func TestServerDirsLifecycle(t *testing.T) {
	tmp := t.TempDir()
	root, backups := filepath.Join(tmp, "servers"), filepath.Join(tmp, "backups")
	d := NewServerDirs(root, backups, os.Getuid(), os.Getgid())
	d.now = func() time.Time { return time.Unix(100, 0) }

	path, err := d.Create(id)
	if err != nil || path != filepath.Join(root, id) {
		t.Fatalf("Create = %q, %v", path, err)
	}
	if _, err := d.Create(id); err == nil {
		t.Fatal("creating an existing directory must fail")
	}
	if err := os.WriteFile(filepath.Join(path, "level.dat"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	backup := filepath.Join(backups, id, "B.zip")
	if err := os.MkdirAll(filepath.Dir(backup), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(backup, []byte("zip"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := d.Archive(id); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, ".deleted", id+"-100", "level.dat")); err != nil {
		t.Fatalf("archived file: %v", err)
	}
	if _, err := os.Stat(filepath.Join(backups, ".deleted", id+"-100", "B.zip")); err != nil {
		t.Fatalf("archived backup: %v", err)
	}
	if err := d.Archive(id); err != nil {
		t.Fatalf("archiving a missing directory: %v", err)
	}

	if _, err := d.Create(id); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(backup), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := d.Remove(id); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{path, filepath.Dir(backup)} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Fatalf("after Remove, %s: %v", p, err)
		}
	}
	if err := d.Remove(id); err != nil {
		t.Fatalf("removing a missing directory: %v", err)
	}
}

func TestServerDirsRejectInvalidIDs(t *testing.T) {
	d := NewServerDirs(t.TempDir(), t.TempDir(), os.Getuid(), os.Getgid())
	for _, bad := range []string{"", "..", "../etc", "abcdefghijklmnopqrstuvwxyz", id + "/x"} {
		if _, err := d.Create(bad); err == nil {
			t.Errorf("Create(%q) succeeded", bad)
		}
		if err := d.Remove(bad); err == nil {
			t.Errorf("Remove(%q) succeeded", bad)
		}
		if err := d.Archive(bad); err == nil {
			t.Errorf("Archive(%q) succeeded", bad)
		}
	}
}

func TestServerDirsRemoveDoesNotFollowSymlinks(t *testing.T) {
	outside := t.TempDir()
	keep := filepath.Join(outside, "keep")
	if err := os.WriteFile(keep, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	// The server directory itself is a symlink pointing outside root.
	if err := os.Symlink(outside, filepath.Join(root, id)); err != nil {
		t.Fatal(err)
	}
	if err := NewServerDirs(root, t.TempDir(), os.Getuid(), os.Getgid()).Remove(id); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(keep); err != nil {
		t.Fatalf("file outside root was touched: %v", err)
	}
}

func TestServerDirsPaused(t *testing.T) {
	tmp := t.TempDir()
	root := filepath.Join(tmp, "servers")
	d := NewServerDirs(root, filepath.Join(tmp, "backups"), os.Getuid(), os.Getgid())
	paused := func(want bool) {
		t.Helper()
		if got, err := d.Paused(id); err != nil || got != want {
			t.Fatalf("Paused = %v, %v; want %v", got, err, want)
		}
	}

	paused(false) // no servers directory yet
	path, err := d.Create(id)
	if err != nil {
		t.Fatal(err)
	}
	paused(false)
	marker := filepath.Join(path, domain.PausedFile)
	if err := os.WriteFile(marker, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	paused(true)

	// Only a regular file counts: the game cannot fake it with a link or a directory.
	if err := os.Remove(marker); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(tmp, "elsewhere")
	if err := os.WriteFile(target, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, marker); err != nil {
		t.Fatal(err)
	}
	paused(false)
	if err := os.Remove(marker); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(marker, 0o750); err != nil {
		t.Fatal(err)
	}
	paused(false)

	if _, err := d.Paused("../x"); err == nil {
		t.Fatal("an invalid id must be refused")
	}
}
