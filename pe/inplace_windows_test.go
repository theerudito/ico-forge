package pe

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestReplaceInPlace(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	original, err := os.ReadFile(executable)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "selected.exe")
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	beforeInfo, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	icon := filepath.Join("..", "build", "windows", "icon.ico")
	stream := path + ":user-notes"
	if err := os.WriteFile(stream, []byte("keep these notes"), 0600); err != nil {
		t.Skipf("named streams unavailable on this filesystem: %v", err)
	}

	t.Run("updates selected executable without creating a copy", func(t *testing.T) {
		if err := ReplaceInPlace(path, icon, map[string]string{"ProductName": "In-place test"}); err != nil {
			t.Fatal(err)
		}
		updated, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Equal(original, updated) {
			t.Fatal("selected executable was not modified")
		}
		if err := ValidateExecutable(path); err != nil {
			t.Fatal(err)
		}
		notes, err := os.ReadFile(stream)
		if err != nil || string(notes) != "keep these notes" {
			t.Fatalf("named stream lost: %q, %v", notes, err)
		}
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != beforeInfo.Mode().Perm() {
			t.Fatalf("mode changed: %v to %v", beforeInfo.Mode(), info.Mode())
		}
		entries, err := os.ReadDir(filepath.Dir(path))
		if err != nil || len(entries) != 1 {
			t.Fatalf("unexpected files after replacement: %v, %v", entries, err)
		}
	})

	t.Run("failed edit leaves original unchanged", func(t *testing.T) {
		before, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := ReplaceInPlace(path, filepath.Join(t.TempDir(), "missing.ico"), nil); err == nil {
			t.Fatal("expected an error")
		}
		after, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(before, after) {
			t.Fatalf("failed edit modified selected executable: %v", err)
		}
	})
}
