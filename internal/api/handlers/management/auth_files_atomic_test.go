package management

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestManagementReplacesAuthFilesAtomically(t *testing.T) {
	const original = `{"type":"test","disabled":false}`
	const updated = `{"type":"test","disabled":true}`
	for _, operation := range []string{"disable", "upload", "rollback"} {
		for _, kind := range []string{"regular", "symlink"} {
			t.Run(operation+"/"+kind, func(t *testing.T) {
				dir := t.TempDir()
				target := filepath.Join(dir, "account.json")
				if errWrite := os.WriteFile(target, []byte(original), 0o644); errWrite != nil {
					t.Fatal(errWrite)
				}
				before, errStat := os.Stat(target)
				if errStat != nil {
					t.Fatal(errStat)
				}
				path := target
				if kind == "symlink" {
					path = filepath.Join(dir, "link.json")
					if errLink := os.Symlink(filepath.Base(target), path); errLink != nil {
						t.Skipf("symlinks unavailable: %v", errLink)
					}
				}
				switch operation {
				case "disable":
					if errDisable := setSourceAuthFileDisabled(path, true); errDisable != nil {
						t.Fatal(errDisable)
					}
				case "upload":
					if errUpload := (&Handler{}).writeAuthFileBytes(path, []byte(updated), nil); errUpload != nil {
						t.Fatal(errUpload)
					}
				case "rollback":
					(*Handler)(nil).restoreOverwrittenPluginRecord(t.Context(), savedPluginRecordRollback{prevDiskBytes: []byte(updated)}, path)
				}
				after, errStat := os.Stat(target)
				if errStat != nil {
					t.Fatal(errStat)
				}
				if os.SameFile(before, after) {
					t.Fatal("credential changed in place")
				}
				if runtime.GOOS != "windows" && after.Mode().Perm() != 0o600 {
					t.Fatalf("permissions = %o, want 0600", after.Mode().Perm())
				}
				if kind == "symlink" {
					if _, errLink := os.Readlink(path); errLink != nil {
						t.Fatalf("lost symlink: %v", errLink)
					}
				}
				raw, errRead := os.ReadFile(target)
				if errRead != nil || !jsonPayloadsEqualOrBytesEqual(raw, []byte(updated)) {
					t.Fatalf("credential wasn't updated: %v", errRead)
				}
			})
		}
	}
}

func TestRestoreMissingAuthFileThroughSymlink(t *testing.T) {
	dir, shared := t.TempDir(), t.TempDir()
	sub := filepath.Join(shared, "sub")
	if errMkdir := os.Mkdir(sub, 0o700); errMkdir != nil {
		t.Fatal(errMkdir)
	}
	if errLink := os.Symlink(sub, filepath.Join(dir, "alias")); errLink != nil {
		t.Skipf("symlinks unavailable: %v", errLink)
	}
	link := filepath.Join(dir, "account.json")
	if errLink := os.Symlink(filepath.FromSlash("alias/../account.json"), link); errLink != nil {
		t.Fatal(errLink)
	}
	(*Handler)(nil).restoreOverwrittenPluginRecord(t.Context(), savedPluginRecordRollback{prevDiskBytes: []byte("{}")}, link)
	if data, errRead := os.ReadFile(filepath.Join(shared, "account.json")); errRead != nil || string(data) != "{}" {
		t.Fatalf("rollback failed to restore the missing target: %v", errRead)
	}
}

func TestReplaceLongAuthFilename(t *testing.T) {
	path := filepath.Join(t.TempDir(), strings.Repeat("a", 250)+".json")
	if errWrite := os.WriteFile(path, []byte("{}"), 0o600); errWrite != nil {
		t.Skipf("filesystem doesn't support 255-byte filenames: %v", errWrite)
	}
	if errReplace := replaceAuthFile(path, []byte(`{"type":"test"}`)); errReplace != nil {
		t.Fatal(errReplace)
	}
}
