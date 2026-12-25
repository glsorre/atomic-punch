// Package githubtest is a fake of the parts of GitHub that punch uses, so tests
// do not depend on live Upstreams.
package githubtest

import (
	"cmp"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"testing"
)

// DefaultRepo is the repository of a Release that names none.
const DefaultRepo = "acme/demo"

// Release is one release of a repository.
type Release struct {
	Repo       string // "owner/name", or "" for DefaultRepo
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
	return StartServer(t, releases...).URL
}

// Server is a running fake whose releases can change.
type Server struct {
	URL string // the API's base URL

	mu        sync.Mutex
	releases  []Release
	downloads int
	requests  int
}

// StartServer serves releases in the given order.
func StartServer(t *testing.T, releases ...Release) *Server {
	t.Helper()
	s := &Server{releases: releases}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /repos/{owner}/{name}/releases", s.list)
	mux.HandleFunc("GET /repos/{owner}/{name}/releases/tags/{tag}", s.byTag)
	mux.HandleFunc("GET /download/{owner}/{name}/{tag}/{file}", s.download)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	s.URL = server.URL
	return s
}

// SetReleases replaces every release.
func (s *Server) SetReleases(releases ...Release) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.releases = releases
}

// Downloads counts the files downloaded so far.
func (s *Server) Downloads() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.downloads
}

// Requests counts the requests to the API so far, which leaves out downloads.
func (s *Server) Requests() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.requests
}

func (s *Server) list(w http.ResponseWriter, req *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.requests++
	listed := []map[string]any{}
	for _, r := range s.releases {
		if r.isIn(req) {
			listed = append(listed, s.describe(r))
		}
	}
	size := queryInt(req, "per_page", 30)
	start := min((queryInt(req, "page", 1)-1)*size, len(listed))
	end := min(start+size, len(listed))
	if end < len(listed) {
		w.Header().Set("Link", `<https://api.github.com/next>; rel="next"`)
	}
	json.NewEncoder(w).Encode(listed[start:end])
}

func (s *Server) byTag(w http.ResponseWriter, req *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.requests++
	for _, r := range s.releases {
		if r.isIn(req) && r.Tag == req.PathValue("tag") {
			json.NewEncoder(w).Encode(s.describe(r))
			return
		}
	}
	http.NotFound(w, req)
}

// describe returns r as the API presents it.
func (s *Server) describe(r Release) map[string]any {
	assets := []map[string]any{}
	for _, f := range r.Files {
		assets = append(assets, map[string]any{
			"name":                 f.Name,
			"browser_download_url": s.URL + "/download/" + r.repo() + "/" + r.Tag + "/" + f.Name,
			"digest":               f.digest(),
		})
	}
	return map[string]any{
		"tag_name":   r.Tag,
		"prerelease": r.Prerelease,
		"draft":      false,
		"assets":     assets,
	}
}

func (s *Server) download(w http.ResponseWriter, req *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range s.releases {
		for _, f := range r.Files {
			if r.isIn(req) && r.Tag == req.PathValue("tag") && f.Name == req.PathValue("file") {
				s.downloads++
				fmt.Fprint(w, f.Content)
				return
			}
		}
	}
	http.NotFound(w, req)
}

func (r Release) repo() string { return cmp.Or(r.Repo, DefaultRepo) }

// isIn reports whether r belongs to the repository in the request's path.
func (r Release) isIn(req *http.Request) bool {
	return r.repo() == req.PathValue("owner")+"/"+req.PathValue("name")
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
