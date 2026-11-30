// Package fsutil has the one way the daemon replaces a file: written beside it, then renamed
// over it, so a power cut or a crash leaves the old file or the new one, never half of one.
package fsutil

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// WriteAtomic replaces path with data (mode for a new file): written to path+".tmp", then
// renamed. No fsync: for state the daemon can make again (docs/storage.md); what must survive a
// power cut right after the write goes through WriteAtomicSync.
func WriteAtomic(path string, data []byte, mode os.FileMode) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, mode); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

// WriteJSONAtomic is WriteAtomic of v as JSON (indented when indent is set) and a newline.
func WriteJSONAtomic(path string, v any, mode os.FileMode, indent bool) error {
	var b []byte
	var err error
	if indent {
		b, err = json.MarshalIndent(v, "", "  ")
	} else {
		b, err = json.Marshal(v)
	}
	if err != nil {
		return err
	}
	return WriteAtomic(path, append(b, '\n'), mode)
}

// WriteAtomicSync replaces path with data, mode 0600, and waits for the disk: the data is synced
// before the rename and the directory after it. For what the Wi-Fi setup page writes, files a
// speaker cannot be reached without (the Wi-Fi networks, the SSH keys, its edit of the config;
// the daemon's own config writes use WriteAtomic and keep a .bak). The temporary file has a
// random name in the same directory.
func WriteAtomicSync(path string, data []byte) error {
	dir := filepath.Dir(path)
	f, err := os.CreateTemp(dir, "."+filepath.Base(path)+".")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err := f.Chmod(0o600); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		return err
	}
	if d, err := os.Open(dir); err == nil {
		d.Sync()
		d.Close()
	}
	return nil
}
