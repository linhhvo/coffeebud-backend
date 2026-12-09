package utils

import (
	"os"
	"strings"
)

// AssetBaseURL returns the prefix for asset URLs, always with a trailing slash.
// An empty value means assets are unconfigured; callers should treat it as
// "nothing matches" rather than "everything matches".
func AssetBaseURL() string {
	base := os.Getenv("R2_ASSET_URL")
	if base == "" {
		return ""
	}
	if !strings.HasSuffix(base, "/") {
		base += "/"
	}
	return base
}
