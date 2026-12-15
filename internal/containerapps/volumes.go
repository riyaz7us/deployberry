package containerapps

import (
	"encoding/json"
	"fmt"
	"path"
	"regexp"
	"sort"
	"strings"

	"github.com/riyaz7us/deployberry/internal/shared/errs"
	"github.com/riyaz7us/deployberry/internal/shared/shell"
)

var (
	imageRegex      = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._/:@-]*$`)
	volumePathRegex = regexp.MustCompile(`^/[a-zA-Z0-9._/@+-]+$`)
	nonAlphanumeric = regexp.MustCompile(`[^a-zA-Z0-9]+`)
)

// cleanVolumePaths validates the container paths whose data the user wants to keep.
func cleanVolumePaths(paths []string) ([]string, error) {
	var result []string
	for _, p := range paths {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		clean := path.Clean(p)
		if !volumePathRegex.MatchString(p) || clean == "/" {
			return nil, fmt.Errorf("invalid data folder %q: enter an absolute path inside the container, such as /data", p)
		}
		result = append(result, clean)
	}
	return result, nil
}

// imageVolumePaths pulls an image and returns the data folders it declares. Docker would keep
// those in unnamed volumes, which are lost track of when the container is removed.
func imageVolumePaths(image string) ([]string, error) {
	ref := shell.EscapeShellArg(image)
	pull := shell.ExecuteCommand("docker pull -q " + ref)
	// An image that was built on this server cannot be pulled, but can be inspected
	res := shell.ExecuteCommand("docker image inspect --format '{{json .Config.Volumes}}' " + ref)
	if !res.Success {
		if !pull.Success {
			return nil, fmt.Errorf("Failed to pull the image %s: %w", image, pull.Error)
		}
		return nil, fmt.Errorf("Failed to inspect the image %s: %w", image, res.Error)
	}
	return parseImageVolumes(res.Output)
}

func parseImageVolumes(output string) ([]string, error) {
	var declared map[string]struct{}
	if err := json.Unmarshal([]byte(output), &declared); err != nil {
		return nil, errs.Wrap(err, "Failed to read the image's volumes")
	}
	var result []string
	for p := range declared {
		// Docker still gives unusual paths an unnamed volume, so skipping them is safe
		if clean := path.Clean(p); volumePathRegex.MatchString(p) && clean != "/" {
			result = append(result, clean)
		}
	}
	sort.Strings(result)
	return result, nil
}

// volumeYAML returns the service's volumes section and the top-level one for the given paths.
func volumeYAML(paths []string) (service, topLevel string) {
	seen := make(map[string]bool)
	names := make(map[string]bool)
	for _, p := range paths {
		if seen[p] {
			continue
		}
		seen[p] = true

		base := "data-" + strings.Trim(nonAlphanumeric.ReplaceAllString(p, "-"), "-")
		name := base
		for i := 2; names[name]; i++ {
			name = fmt.Sprintf("%s-%d", base, i)
		}
		names[name] = true

		service += fmt.Sprintf("      - \"%s:%s\"\n", name, p)
		topLevel += fmt.Sprintf("  %s:\n", name)
	}
	if service == "" {
		return "", ""
	}
	return "    volumes:\n" + service, "volumes:\n" + topLevel
}
