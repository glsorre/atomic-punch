// Package sitetest is a fake of the sites where Node, Go, Java, .NET, Zig, Rust and
// Python's builds are published, so tests do not depend on live Upstreams.
package sitetest

import (
	"crypto/sha256"
	"crypto/sha512"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// Release is one release on a site.
type Release struct {
	Version string // without "v", "go" or "jdk-"; for Python with the build, as in "3.14.11+20261215"
	LTS     bool   // for Node, Java and .NET only
	// EndOfLife is whether the release's line is no longer supported, for .NET only.
	EndOfLife bool
	Files     []File
}

// File is a file of a Release.
type File struct {
	Name    string
	Content string
	// NoChecksum leaves the file out of Node's list of checksums, or its checksum
	// out of .NET's metadata, Rust's manifest or the index of Python's builds.
	NoChecksum bool
	// SHA512 is what .NET's metadata says instead of the right checksum, if set.
	SHA512 string
}

// Server is a running fake whose releases can change.
type Server struct {
	URL string // what upstream.Client needs

	mu        sync.Mutex
	releases  []Release
	requests  int
	downloads int
}

// StartNode serves releases, in the given order, like nodejs.org.
func StartNode(t *testing.T, releases ...Release) *Server {
	t.Helper()
	s := &Server{releases: releases}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /index.json", s.nodeIndex)
	mux.HandleFunc("GET /{version}/SHASUMS256.txt", s.nodeChecksums)
	mux.HandleFunc("GET /{version}/{file}", s.download)
	return s.start(t, mux)
}

// StartGo serves releases, in the given order, like go.dev.
func StartGo(t *testing.T, releases ...Release) *Server {
	t.Helper()
	s := &Server{releases: releases}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", s.goIndex)
	mux.HandleFunc("GET /{file}", s.download)
	return s.start(t, mux)
}

// adoptiumPage is how many releases the fake has on a page.
const adoptiumPage = 2

// StartAdoptium serves releases, in the given order, like Adoptium's API. As
// there, several of them can be parts of one release.
func StartAdoptium(t *testing.T, releases ...Release) *Server {
	t.Helper()
	s := &Server{releases: releases}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /info/available_releases", s.adoptiumLines)
	mux.HandleFunc("GET /assets/version/{range}", s.adoptiumReleases)
	mux.HandleFunc("GET /{file}", s.download)
	return s.start(t, mux)
}

// StartDotnet serves releases, in the given order, like Microsoft's metadata for
// .NET. As there, file names do not tell versions apart, but URLs do.
func StartDotnet(t *testing.T, releases ...Release) *Server {
	t.Helper()
	s := &Server{releases: releases}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /releases-index.json", s.dotnetIndex)
	mux.HandleFunc("GET /{line}/releases.json", s.dotnetLine)
	mux.HandleFunc("GET /Sdk/{version}/{file}", s.dotnetDownload)
	return s.start(t, mux)
}

// StartZig serves releases, like ziglang.org. As there, the index also has the
// development build, whose files are here those of the first release.
func StartZig(t *testing.T, releases ...Release) *Server {
	t.Helper()
	s := &Server{releases: releases}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /index.json", s.zigIndex)
	mux.HandleFunc("GET /{version}/{file}", s.download)
	return s.start(t, mux)
}

// rustDate is the date of every release on the fake of Rust's site.
const rustDate = "2026-12-24"

// StartRust serves releases, like static.rust-lang.org. As there, the list of
// manifests also has moving names, and can have a release more than once.
func StartRust(t *testing.T, releases ...Release) *Server {
	t.Helper()
	s := &Server{releases: releases}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /manifests.txt", s.rustManifests)
	mux.HandleFunc("GET /dist/{manifest}", s.rustManifest)
	mux.HandleFunc("GET /dist/"+rustDate+"/{file}", s.download)
	return s.start(t, mux)
}

// StartPython serves releases, in the given order, like Astral's index of
// python-build-standalone and GitHub, which has the files.
func StartPython(t *testing.T, releases ...Release) *Server {
	t.Helper()
	s := &Server{releases: releases}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /python-build-standalone.ndjson", s.pythonIndex)
	mux.HandleFunc("GET /download/{build}/{file}", s.download)
	return s.start(t, mux)
}

func (s *Server) start(t *testing.T, handler http.Handler) *Server {
	server := httptest.NewServer(handler)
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

// Requests counts the requests so far, which leaves out downloads.
func (s *Server) Requests() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.requests
}

// Downloads counts the files downloaded so far.
func (s *Server) Downloads() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.downloads
}

func (s *Server) nodeIndex(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.requests++
	index := []map[string]any{}
	for _, r := range s.releases {
		files := []string{"src", "win-x64-zip"}
		for _, f := range r.Files {
			switch {
			case strings.HasSuffix(f.Name, "-darwin-arm64.tar.gz"):
				files = append(files, "osx-arm64-tar")
			case strings.HasSuffix(f.Name, "-linux-x64.tar.gz"):
				files = append(files, "linux-x64")
			case strings.HasSuffix(f.Name, "-linux-arm64.tar.gz"):
				files = append(files, "linux-arm64")
			}
		}
		var lts any = false
		if r.LTS {
			lts = "Codename"
		}
		index = append(index, map[string]any{"version": "v" + r.Version, "lts": lts, "files": files})
	}
	json.NewEncoder(w).Encode(index)
}

func (s *Server) nodeChecksums(w http.ResponseWriter, req *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.requests++
	for _, r := range s.releases {
		if "v"+r.Version != req.PathValue("version") {
			continue
		}
		for _, f := range r.Files {
			if !f.NoChecksum {
				fmt.Fprintf(w, "%s  %s\n", f.sha256(), f.Name)
			}
		}
		return
	}
	http.NotFound(w, req)
}

func (s *Server) goIndex(w http.ResponseWriter, req *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.requests++
	if req.FormValue("mode") != "json" || req.FormValue("include") != "all" {
		http.Error(w, "the real site would leave out old versions", http.StatusBadRequest)
		return
	}
	index := []map[string]any{}
	for _, r := range s.releases {
		files := []map[string]any{}
		for _, f := range r.Files {
			files = append(files, map[string]any{"filename": f.Name, "sha256": f.sha256()})
		}
		index = append(index, map[string]any{
			"version": "go" + r.Version,
			"stable":  !strings.Contains(r.Version, "rc"),
			"files":   files,
		})
	}
	json.NewEncoder(w).Encode(index)
}

func (s *Server) adoptiumLines(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.requests++
	lts := []int{}
	for _, r := range s.releases {
		if r.LTS {
			major, _ := strconv.Atoi(strings.FieldsFunc(r.Version, func(c rune) bool { return c == '.' || c == '+' })[0])
			lts = append(lts, major)
		}
	}
	json.NewEncoder(w).Encode(map[string]any{"available_lts_releases": lts})
}

func (s *Server) adoptiumReleases(w http.ResponseWriter, req *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.requests++
	for key, want := range map[string]string{"vendor": "eclipse", "image_type": "jdk", "heap_size": "normal",
		"jvm_impl": "hotspot", "project": "jdk", "release_type": "ga", "sort_order": "DESC"} {
		if req.FormValue(key) != want {
			http.Error(w, "the real API would add other builds, or order them otherwise", http.StatusBadRequest)
			return
		}
	}
	page, _ := strconv.Atoi(req.FormValue("page"))
	start := min(page*adoptiumPage, len(s.releases))
	end := min(start+adoptiumPage, len(s.releases))
	if end < len(s.releases) {
		w.Header().Set("Link", fmt.Sprintf(`<http://%s%s?page=%d>; rel="next"`, req.Host, req.URL.Path, page+1))
	}
	listed := []map[string]any{}
	for _, r := range s.releases[start:end] {
		name := "jdk-" + r.Version
		if strings.HasPrefix(r.Version, "8u") {
			name = "jdk" + r.Version
		}
		binaries := []map[string]any{}
		for _, f := range r.Files {
			binaries = append(binaries, map[string]any{"package": map[string]any{
				"name": f.Name, "link": "http://" + req.Host + "/" + f.Name, "checksum": f.sha256(),
			}})
		}
		listed = append(listed, map[string]any{"release_name": name, "binaries": binaries})
	}
	json.NewEncoder(w).Encode(listed)
}

// dotnetLineOf returns the line of a version, such as "10.0".
func dotnetLineOf(version string) string {
	numbers := strings.SplitN(version, ".", 3)
	return numbers[0] + "." + numbers[1]
}

func (s *Server) dotnetIndex(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.requests++
	index := []map[string]any{}
	listed := map[string]bool{}
	for _, r := range s.releases {
		if line := dotnetLineOf(r.Version); !listed[line] {
			listed[line] = true
			index = append(index, map[string]any{"channel-version": line})
		}
	}
	json.NewEncoder(w).Encode(map[string]any{"releases-index": index})
}

func (s *Server) dotnetLine(w http.ResponseWriter, req *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.requests++
	line := map[string]any{"release-type": "sts", "support-phase": "active"}
	// Some old releases of the runtime have no list of SDKs.
	releases := []map[string]any{{"release-version": "0.0.1", "sdks": nil}}
	for _, r := range s.releases {
		if dotnetLineOf(r.Version) != req.PathValue("line") {
			continue
		}
		if r.LTS {
			line["release-type"] = "lts"
		}
		if r.EndOfLife {
			line["support-phase"] = "eol"
		}
		files := []map[string]any{}
		for _, f := range r.Files {
			sum := f.SHA512
			if sum == "" && !f.NoChecksum {
				sum = fmt.Sprintf("%x", sha512.Sum512([]byte(f.Content)))
			}
			files = append(files, map[string]any{
				"name": f.Name, "url": "http://" + req.Host + "/Sdk/" + r.Version + "/" + f.Name, "hash": sum,
			})
		}
		releases = append(releases, map[string]any{"sdks": []map[string]any{{"version": r.Version, "files": files}}})
	}
	if len(releases) == 1 {
		http.NotFound(w, req)
		return
	}
	line["releases"] = releases
	json.NewEncoder(w).Encode(line)
}

func (s *Server) zigIndex(w http.ResponseWriter, req *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.requests++
	index := map[string]any{}
	for i, r := range s.releases {
		release := map[string]any{"date": "2026-11-02", "notes": "https://ziglang.org/notes"}
		for n, f := range r.Files {
			release[fmt.Sprintf("arch%d-os", n)] = map[string]any{
				"tarball": "http://" + req.Host + "/" + r.Version + "/" + f.Name, "shasum": f.sha256(), "size": strconv.Itoa(len(f.Content)),
			}
		}
		index[r.Version] = release
		if i == 0 {
			development := maps.Clone(release)
			development["version"] = "99.0.0-dev.2015+515fccac4"
			index["master"] = development
		}
	}
	json.NewEncoder(w).Encode(index)
}

func (s *Server) rustManifests(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.requests++
	list := func(date, name string) {
		fmt.Fprintf(w, "static.rust-lang.org/dist/%s/channel-rust-%s.toml\n", date, name)
	}
	list("2016-04-12", "nightly")
	list("2016-04-12", "beta")
	for _, r := range s.releases {
		list("2026-12-22", r.Version) // an earlier attempt at the same release
		list(rustDate, "stable")
		list(rustDate, r.Version)
		list(rustDate, r.Version[:strings.LastIndex(r.Version, ".")])
	}
}

func (s *Server) rustManifest(w http.ResponseWriter, req *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.requests++
	for _, r := range s.releases {
		if "channel-rust-"+r.Version+".toml" != req.PathValue("manifest") {
			continue
		}
		fmt.Fprintf(w, "manifest-version = \"2\"\ndate = %q\n[pkg.cargo]\nversion = \"0.1.0\"\n", rustDate)
		fmt.Fprint(w, "[pkg.rust.target.not-built]\navailable = false\nurl = \"\"\nhash = \"\"\n")
		for i, f := range r.Files {
			sum := f.sha256()
			if f.NoChecksum {
				sum = ""
			}
			url := "http://" + req.Host + "/dist/" + rustDate + "/" + f.Name
			fmt.Fprintf(w, "[pkg.rust.target.arch%d-os]\navailable = true\n", i)
			if strings.HasSuffix(f.Name, ".tar.xz") {
				fmt.Fprintf(w, "url = %q\nhash = \"abcd\"\nxz_url = %q\nxz_hash = %q\n", strings.TrimSuffix(url, "xz")+"gz", url, sum)
			} else {
				fmt.Fprintf(w, "url = %q\nhash = %q\n", url, sum)
			}
		}
		return
	}
	http.NotFound(w, req)
}

func (s *Server) pythonIndex(w http.ResponseWriter, req *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.requests++
	for _, r := range s.releases {
		_, build, _ := strings.Cut(r.Version, "+")
		artifacts := []map[string]any{}
		for _, f := range r.Files {
			sum := f.sha256()
			if f.NoChecksum {
				sum = ""
			}
			artifacts = append(artifacts, map[string]any{
				"url": "http://" + req.Host + "/download/" + build + "/" + strings.ReplaceAll(url.PathEscape(f.Name), "+", "%2B"), "sha256": sum,
			})
		}
		json.NewEncoder(w).Encode(map[string]any{"version": r.Version, "artifacts": artifacts}) // on a line of its own
	}
}

func (s *Server) dotnetDownload(w http.ResponseWriter, req *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range s.releases {
		for _, f := range r.Files {
			if r.Version == req.PathValue("version") && f.Name == req.PathValue("file") {
				s.downloads++
				fmt.Fprint(w, f.Content)
				return
			}
		}
	}
	http.NotFound(w, req)
}

func (s *Server) download(w http.ResponseWriter, req *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range s.releases {
		for _, f := range r.Files {
			if f.Name == req.PathValue("file") {
				s.downloads++
				fmt.Fprint(w, f.Content)
				return
			}
		}
	}
	http.NotFound(w, req)
}

func (f File) sha256() string { return fmt.Sprintf("%x", sha256.Sum256([]byte(f.Content))) }
