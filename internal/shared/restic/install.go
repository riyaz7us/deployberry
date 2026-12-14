package restic

import (
	"bytes"
	"compress/bzip2"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"github.com/riyaz7us/deployberry/internal/shared/globals"
)

// Distributions ship old releases, so the panel downloads this one. To update it, change the version
// and take the checksums from the release's SHA256SUMS file.
const version = "0.20.0"

var checksums = map[string]string{ // of the .bz2 files, by architecture
	"amd64": "0ccd9fa7885074a24603b051e01bf9bd8b5e45d6a1791e9d9887e9e9372107f7",
	"arm64": "1188daded239bccb5952a01d2ad33e77a0d3dc34f9d9fc1e7fdda618d44938ef",
}

var installMu sync.Mutex

// binary returns the path of the restic program and downloads it on first use.
func binary(ctx context.Context) (string, error) {
	installMu.Lock()
	defer installMu.Unlock()

	path := filepath.Join(globals.TOOLS_DIR, "restic-"+version)
	if _, err := os.Stat(path); err == nil {
		return path, nil
	}
	checksum, ok := checksums[runtime.GOARCH]
	if !ok {
		return "", fmt.Errorf("backups are not supported on %s", runtime.GOARCH)
	}

	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	url := fmt.Sprintf("https://github.com/restic/restic/releases/download/v%s/restic_%s_linux_%s.bz2", version, version, runtime.GOARCH)
	program, err := download(ctx, url, checksum)
	if err != nil {
		return "", fmt.Errorf("failed to install restic: %w", err)
	}

	if err := os.MkdirAll(globals.TOOLS_DIR, 0755); err != nil {
		return "", err
	}
	temp := path + ".new"
	if err := os.WriteFile(temp, program, 0755); err != nil {
		return "", errors.Join(err, os.Remove(temp))
	}
	return path, os.Rename(temp, path)
}

func download(ctx context.Context, url, checksum string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: %s", url, resp.Status)
	}
	packed, err := io.ReadAll(io.LimitReader(resp.Body, 100<<20))
	if err != nil {
		return nil, err
	}
	if sum := sha256.Sum256(packed); hex.EncodeToString(sum[:]) != checksum {
		return nil, errors.New("the download does not have the expected checksum")
	}
	return io.ReadAll(bzip2.NewReader(bytes.NewReader(packed)))
}
