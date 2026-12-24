package server

import (
	"embed"
	"errors"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"

	log "github.com/sirupsen/logrus"
)

var (
	//go:embed static/*
	static         embed.FS //nolint
	staticBasePath = "static"
	indexHtmlFile  = staticBasePath + "/index.html"
)

const (
	ContentType   = "Content-Type"
	ContentLength = "Content-Length"
	CacheControl  = "Cache-Control"

	// immutableCacheControl lets the browser keep a content-hashed bundle for a year without
	// revalidating it. The bundle's file name changes whenever its content changes, so a new
	// release is always fetched through the (never cached) index.html that references it.
	immutableCacheControl = "public, max-age=31536000, immutable"
)

// noCacheHeaders are sent with index.html so that the browser always revalidates it and picks
// up the bundle referenced by the currently running version. They match the Argo CD server,
// except that Expires is written as an HTTP date (GMT) rather than in the server's local time.
var noCacheHeaders = map[string]string{
	"Expires":         time.Unix(0, 0).UTC().Format(http.TimeFormat),
	CacheControl:      "no-cache, private, max-age=0",
	"Pragma":          "no-cache",
	"X-Accel-Expires": "0",
}

// mainJsBundleRegex matches the content-hashed main bundle emitted by the UI build
// (webpack output.filename '[name].[chunkhash].js', e.g. main.32b17f1cfde65fe00500.js).
var mainJsBundleRegex = regexp.MustCompile(`^main\.[0-9a-f]{20}\.js$`)

// isMainJsBundle reports whether filePath is the content-hashed main UI bundle.
func isMainJsBundle(filePath string) bool {
	return mainJsBundleRegex.MatchString(path.Base(filePath))
}

func (s *ArgoRolloutsServer) staticFileHttpHandler(w http.ResponseWriter, r *http.Request) {
	requestedURI := path.Clean(r.RequestURI)
	rootPath := path.Clean("/" + s.Options.RootPath)
	trimmedPath := strings.TrimPrefix(requestedURI, rootPath)

	if requestedURI == "/" && rootPath != "/" {
		http.Redirect(w, r, rootPath+"/", http.StatusFound)
		return
	}

	// Perform strict validation
	if strings.Contains(trimmedPath, "..") {
		log.Warnf("Potentially malicious path detected: %s", requestedURI)
		http.NotFound(w, r)
		return
	}

	//If the rootPath is not in the prefix 404
	if !strings.HasPrefix(requestedURI, rootPath) {
		http.NotFound(w, r)
		return
	}

	embedPath := path.Join(staticBasePath, trimmedPath)

	//If the rootPath is the requestedURI, serve index.html
	if requestedURI == rootPath {
		embedPath = indexHtmlFile
	}

	fileBytes, err := static.ReadFile(embedPath)
	if err != nil {
		if fileNotExistsOrIsDirectoryError(err) {
			// send index.html, because UI will use path based router in React
			fileBytes, _ = static.ReadFile(indexHtmlFile)
			embedPath = indexHtmlFile
		} else {
			log.Errorf("Error reading file %s: %v", embedPath, err)
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
	}

	if embedPath == indexHtmlFile {
		fileBytes = withRootPath(fileBytes, s.Options.RootPath)
		for k, v := range noCacheHeaders {
			w.Header().Set(k, v)
		}
	} else if isMainJsBundle(embedPath) {
		// Only the bundle that was actually found is cached. A request for a bundle that no
		// longer exists (e.g. a stale tab after an upgrade) falls back to index.html above and
		// gets the no-cache headers instead.
		w.Header().Set(CacheControl, immutableCacheControl)
	}

	w.Header().Set(ContentType, determineMimeType(embedPath))
	w.Header().Set(ContentLength, strconv.Itoa(len(fileBytes)))
	w.WriteHeader(http.StatusOK)
	_, err = w.Write(fileBytes)
	if err != nil {
		log.Errorf("Error writing response: %v", err)
	}
}

func fileNotExistsOrIsDirectoryError(err error) bool {
	if errors.Is(err, fs.ErrNotExist) {
		return true
	}
	pathErr, isPathError := err.(*fs.PathError)
	return isPathError && strings.Contains(pathErr.Error(), "is a directory")
}

func determineMimeType(fileName string) string {
	idx := strings.LastIndex(fileName, ".")
	if idx >= 0 {
		mimeType := mime.TypeByExtension(fileName[idx:])
		if len(mimeType) > 0 {
			return mimeType
		}
	}
	return "text/plain"
}

var re = regexp.MustCompile(`<base href=".*".*/>`)

func withRootPath(fileContent []byte, rootpath string) []byte {
	var temp = re.ReplaceAllString(string(fileContent), `<base href="`+path.Clean("/"+rootpath)+`/" />`)
	return []byte(temp)
}
