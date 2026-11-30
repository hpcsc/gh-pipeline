package view

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"net/http"
	"path"
)

//go:embed assets
var assetFiles embed.FS

var contentTypes = map[string]string{
	".css":   "text/css; charset=utf-8",
	".js":    "text/javascript; charset=utf-8",
	".woff2": "font/woff2",
}

var bundle = newAssets()

func AssetPath(name string) string {
	return bundle.pathOf(name)
}

type asset struct {
	content     []byte
	contentType string
}

type assets struct {
	paths  map[string]string
	served map[string]asset
}

func newAssets() *assets {
	a := &assets{paths: map[string]string{}, served: map[string]asset{}}
	entries, _ := assetFiles.ReadDir("assets")
	var stylesheets []string
	for _, entry := range entries {
		contentType, served := contentTypes[path.Ext(entry.Name())]
		switch {
		case !served:
		case path.Ext(entry.Name()) == ".css":
			stylesheets = append(stylesheets, entry.Name())
		default:
			content, _ := assetFiles.ReadFile("assets/" + entry.Name())
			a.add(entry.Name(), content, contentType)
		}
	}
	for _, name := range stylesheets {
		content, _ := assetFiles.ReadFile("assets/" + name)
		a.add(name, a.withPaths(content), contentTypes[".css"])
	}
	return a
}

func (a *assets) withPaths(stylesheet []byte) []byte {
	for name, at := range a.paths {
		stylesheet = bytes.ReplaceAll(stylesheet, []byte(`url("`+name+`")`), []byte(`url("`+at+`")`))
	}
	return stylesheet
}

func (a *assets) add(name string, content []byte, contentType string) {
	hash := sha256.Sum256(content)
	at := AssetsPath + hex.EncodeToString(hash[:]) + "/" + name
	a.paths[name] = at
	a.served[at] = asset{content: content, contentType: contentType}
}

func (a *assets) pathOf(name string) string {
	return a.paths[name]
}

func (a *assets) serve(w http.ResponseWriter, r *http.Request) {
	served, found := a.served[r.URL.Path]
	if !found {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", served.contentType)
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	_, _ = w.Write(served.content)
}
