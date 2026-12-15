package containerapps

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/riyaz7us/deployberry/internal/containerapps/manifest"
	"github.com/riyaz7us/deployberry/internal/shared/errs"
	"github.com/riyaz7us/deployberry/internal/shared/globals"
)

const (
	registryBaseURL = "https://raw.githubusercontent.com/riyaz7us/deployberry-manifests/refs/heads/master/containerapps"
)

// registryHTTPClient bounds registry requests so handlers cannot hang indefinitely
var registryHTTPClient = &http.Client{Timeout: 30 * time.Second}

type AppIndexItem struct {
	Slug        string   `json:"slug"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Icon        string   `json:"icon"`
	Tags        []string `json:"tags"`
}

func FetchLocalRegistryIndex() ([]AppIndexItem, error) {
	indexPath := filepath.Join(globals.REGISTRY_PATH, "containerapps", "index.json")
	indexfile, err := os.ReadFile(indexPath)
	if err != nil {
		// Fallback: check if it's placed directly in REGISTRY_PATH with a prefix or name
		indexPath = filepath.Join(globals.REGISTRY_PATH, "container_index.json")
		indexfile, err = os.ReadFile(indexPath)
		if err != nil {
			return nil, errs.Wrap(err, "Failed to read the local registry index")
		}
	}
	var index []AppIndexItem
	if err := json.NewDecoder(bytes.NewReader(indexfile)).Decode(&index); err != nil {
		return nil, errs.Wrap(err, "Failed to decode the local registry index")
	}
	return index, nil
}

func FetchLocalManifest(slug string) (*manifest.Manifest, error) {
	manifestPath := filepath.Join(globals.REGISTRY_PATH, "containerapps", fmt.Sprintf("%s.manifest.yaml", slug))
	manifestFile, err := os.ReadFile(manifestPath)
	if err != nil {
		// Fallback to check directly in registry path (e.g. for wordpress-container.manifest.yaml)
		manifestPath = filepath.Join(globals.REGISTRY_PATH, fmt.Sprintf("%s.manifest.yaml", slug))
		manifestFile, err = os.ReadFile(manifestPath)
		if err != nil {
			return nil, errs.Wrapf(err, "Failed to read the local manifest of %s", slug)
		}
	}
	parsedData, err := manifest.Parse(manifestFile)
	return parsedData, err
}

// fetchRemoteFile downloads a single file from the remote manifest registry
func fetchRemoteFile(name string) ([]byte, error) {
	resp, err := registryHTTPClient.Get(registryBaseURL + "/" + name)
	if err != nil {
		return nil, errs.Wrapf(err, "Failed to download %s from the app registry", name)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, errs.Newf("The app registry returned status %d for %s", resp.StatusCode, name)
	}
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, errs.Wrapf(err, "Failed to download %s from the app registry", name)
	}
	return data, nil
}

// FetchRegistryIndex grabs the index.json from GitHub or dev path
func FetchRegistryIndex() ([]AppIndexItem, error) {
	if globals.IsDevelopment() {
		return FetchLocalRegistryIndex()
	}
	data, err := fetchRemoteFile("index.json")
	if err != nil {
		return nil, err
	}

	var index []AppIndexItem
	if err := json.Unmarshal(data, &index); err != nil {
		return nil, errs.Wrap(err, "Failed to decode the registry index")
	}
	return index, nil
}

// FetchManifest downloads a specific manifest by slug
func FetchManifest(slug string) (*manifest.Manifest, error) {
	if globals.IsDevelopment() {
		return FetchLocalManifest(slug)
	}
	data, err := fetchRemoteFile(fmt.Sprintf("%s.manifest.yaml", slug))
	if err != nil {
		return nil, err
	}
	return manifest.Parse(data)
}
