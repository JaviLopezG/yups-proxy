package ui

import (
	"embed"
	"fmt"
	"html/template"
	"io/fs"
	"net/http"

	"github.com/javilopezg/yups-proxy/internal/checker"
	"github.com/javilopezg/yups-proxy/internal/i18n"
	"golang.org/x/text/language"
)

//go:embed templates/*
var templatesFS embed.FS

//go:embed static/*
var staticFS embed.FS

// templateSet holds one language's parsed templates.
type templateSet struct {
	index   *template.Template
	results *template.Template
	help    *template.Template
	status  *template.Template
}

// Renderer handles HTML template rendering for every supported language.
type Renderer struct {
	sets        map[language.Tag]*templateSet
	fallback    *templateSet
	fallbackTag language.Tag
}

// NewRenderer parses the embedded templates once per supported language.
func NewRenderer(b *i18n.Bundle) (*Renderer, error) {
	paths := map[string]string{
		"index":   "templates/index.html",
		"results": "templates/results.html",
		"help":    "templates/help.html",
		"status":  "templates/status.html",
	}

	contents := make(map[string]string, len(paths))
	for name, path := range paths {
		raw, err := templatesFS.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("failed to read %s: %w", path, err)
		}
		contents[name] = string(raw)
	}

	r := &Renderer{sets: make(map[language.Tag]*templateSet, len(b.Languages()))}
	for _, tag := range b.Languages() {
		fm := b.Translator(tag).FuncMap()
		set := &templateSet{}
		for name, src := range contents {
			tmpl, err := template.New(name).Funcs(fm).Parse(src)
			if err != nil {
				return nil, fmt.Errorf("failed to parse %s for %s: %w", name, tag, err)
			}
			switch name {
			case "index":
				set.index = tmpl
			case "results":
				set.results = tmpl
			case "help":
				set.help = tmpl
			case "status":
				set.status = tmpl
			}
		}
		r.sets[tag] = set
	}

	r.fallbackTag = b.Languages()[0]
	r.fallback = r.sets[r.fallbackTag]
	return r, nil
}

// set returns the template set for lang, falling back to the source language.
func (r *Renderer) set(lang language.Tag) (*templateSet, language.Tag) {
	if s, ok := r.sets[lang]; ok {
		return s, lang
	}
	return r.fallback, r.fallbackTag
}

// IndexViewData contains data required to render the homepage.
type IndexViewData struct {
	PrefixURL string
	Lang      string
}

// RenderIndex renders the Google-style minimal homepage.
func (r *Renderer) RenderIndex(w http.ResponseWriter, lang language.Tag, data IndexViewData) error {
	set, tag := r.set(lang)
	data.Lang = tag.String()
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	return set.index.Execute(w, data)
}

// HelpViewData contains data required to render the help / step-by-step page.
type HelpViewData struct {
	ErrorMessage string
	BaseURL      string
	Lang         string
}

// RenderHelp renders the step-by-step help and guide page.
func (r *Renderer) RenderHelp(w http.ResponseWriter, lang language.Tag, data HelpViewData, statusCode int) error {
	set, tag := r.set(lang)
	data.Lang = tag.String()
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if statusCode > 0 {
		w.WriteHeader(statusCode)
	}
	return set.help.Execute(w, data)
}

// ResultsViewData contains data required to render the preview/links page.
type ResultsViewData struct {
	Service            string
	Card               any
	FirstSeenFormatted string
	Proxies            []ProxyLink
	ActiveProxies      []ProxyLink
	ManualProxies      []ProxyLink
	InactiveProxies    []ProxyLink
	Lang               string
}

// ProxyLink represents an available proxy destination for the results page.
type ProxyLink struct {
	Tech           string
	Description    string
	DestinationURL string
	Status         string
	StatusLabel    string
	StatusClass    string
}

// RenderResults renders the proxy results & smart card page.
func (r *Renderer) RenderResults(w http.ResponseWriter, lang language.Tag, data ResultsViewData) error {
	set, tag := r.set(lang)
	data.Lang = tag.String()
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	return set.results.Execute(w, data)
}

// StatusViewData contains data required to render the proxy health status page.
type StatusViewData struct {
	HasReport         bool
	CheckedAtFormatted string
	DurationFormatted string
	Total             int
	Active            int
	Inactive          int
	Skipped           int
	Fallback          int
	FallbackServices  []string
	ByService         []checker.ServiceCounts
	Results           []checker.CheckResult
	Lang              string
}

// RenderStatus renders the proxy health check status page.
func (r *Renderer) RenderStatus(w http.ResponseWriter, lang language.Tag, data StatusViewData) error {
	set, tag := r.set(lang)
	data.Lang = tag.String()
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	return set.status.Execute(w, data)
}

// StaticFileSystem returns an http.FileSystem serving the embedded static directory.
func StaticFileSystem() http.FileSystem {
	sub, err := fs.Sub(staticFS, "static")
	if err != nil {
		panic(err)
	}
	return http.FS(sub)
}
