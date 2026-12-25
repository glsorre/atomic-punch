// Package githubtest is a fake of the parts of GitHub that punch uses, so tests
// do not depend on live Upstreams.
package githubtest

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
)

// Release is one release of the fake's only repository, "acme/demo".
type Release struct {
	Tag        string
	Prerelease bool
	Files      []File
}

// File is a file attached to a Release.
type File struct {
	Name     string
	Content  string
	Digest   string // overrides the digest GitHub would report for Content
	NoDigest bool   // GitHub reports no digest, as for files older than June 2025
}

// Start serves releases in the given order and returns the API's base URL.
func Start(t *testing.T, releases ...Release) string {
	t.Helper()
	mux := http.NewServeMux()
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	listed := []map[string]any{}
	for _, r := range releases {
		assets := []map[string]any{}
		for _, f := range r.Files {
			path := "/download/" + r.Tag + "/" + f.Name
			mux.HandleFunc("GET "+path, func(w http.ResponseWriter, _ *http.Request) {
				fmt.Fprint(w, f.Content)
			})
			assets = append(assets, map[string]any{
				"name":                 f.Name,
				"browser_download_url": server.URL + path,
				"digest":               f.digest(),
			})
		}
		listed = append(listed, map[string]any{
			"tag_name":   r.Tag,
			"prerelease": r.Prerelease,
			"draft":      false,
			"assets":     assets,
		})
	}

	mux.HandleFunc("GET /repos/acme/demo/releases", func(w http.ResponseWriter, req *http.Request) {
		size := queryInt(req, "per_page", 30)
		start := min((queryInt(req, "page", 1)-1)*size, len(listed))
		end := min(start+size, len(listed))
		if end < len(listed) {
			w.Header().Set("Link", `<https://api.github.com/next>; rel="next"`)
		}
		json.NewEncoder(w).Encode(listed[start:end])
	})
	return server.URL
}

func (f File) digest() any {
	switch {
	case f.NoDigest:
		return nil
	case f.Digest != "":
		return f.Digest
	default:
		return fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(f.Content)))
	}
}

func queryInt(req *http.Request, key string, fallback int) int {
	if n, err := strconv.Atoi(req.URL.Query().Get(key)); err == nil {
		return n
	}
	return fallback
}
