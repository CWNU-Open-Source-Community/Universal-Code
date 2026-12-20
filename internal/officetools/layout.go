package officetools

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// These are the published converter and WASM entry files used by the pinned
// Office 0.2.4 packages. This is an installation layout check, not a smoke
// conversion: availability queries must not execute Node or load a document.
func checkRuntimeLayout(dir string) error {
	const version = "0.2.4"
	base := filepath.Join(dir, "node_modules", "@deepseek-ai")
	for _, name := range []string{"libreoffice-kit", "libreoffice-kit-wasm"} {
		path := filepath.Join(base, name, "package.json")
		info, err := os.Stat(path)
		if err != nil {
			return err
		}
		const maxManifest = 128 << 10
		if !info.Mode().IsRegular() || info.Size() > maxManifest {
			return fmt.Errorf("invalid Office package manifest: %s", path)
		}
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		data, err := io.ReadAll(io.LimitReader(f, maxManifest+1))
		f.Close()
		if err != nil {
			return err
		}
		var pkg struct{ Name, Version string }
		if len(data) > maxManifest || json.Unmarshal(data, &pkg) != nil || pkg.Name != "@deepseek-ai/"+name || pkg.Version != version {
			return fmt.Errorf("expected @deepseek-ai/%s %s in %s", name, version, path)
		}
	}
	for _, rel := range []string{
		"libreoffice-kit/lib/index.js", "libreoffice-kit/lib/worker.js",
		"libreoffice-kit-wasm/prebuilds.json",
		"libreoffice-kit-wasm/assets/dsoffice.cjs", "libreoffice-kit-wasm/assets/dsoffice.wasm",
		"libreoffice-kit-wasm/assets/dsoffice.data", "libreoffice-kit-wasm/assets/dsoffice.data.js.metadata",
	} {
		path := filepath.Join(base, filepath.FromSlash(rel))
		info, err := os.Stat(path)
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() || info.Size() == 0 {
			return fmt.Errorf("Office runtime file is empty or not a regular file: %s", path)
		}
	}
	return nil
}
