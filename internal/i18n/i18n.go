// Package i18n loads the embedded gettext catalogs and resolves the
// language of each HTTP request.
package i18n

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"net/http"
	"strings"

	"github.com/gilramir/gobabel/translate"
	"golang.org/x/text/language"
)

// localesFS holds the catalogs in the Babel layout:
//
//	locales/LANG/LC_MESSAGES/messages.po
//
//go:embed locales
var localesFS embed.FS

// emptyCatalog is the source-language catalog. It has no messages, so every
// lookup falls back to the msgid, which is the original English string.
const emptyCatalog = `msgid ""
msgstr ""
"Language: en\n"
"MIME-Version: 1.0\n"
"Content-Type: text/plain; charset=UTF-8\n"
"Content-Transfer-Encoding: 8bit\n"
"Plural-Forms: nplurals=2; plural=(n != 1);\n"
`

// Bundle holds the catalogs of every language the app ships with and
// resolves the best match for a request.
type Bundle struct {
	bundle  *translate.Bundle
	source  *translate.Translations
	tags    []language.Tag
	matcher language.Matcher
}

// New loads every embedded LOCALE/LC_MESSAGES/messages.po. Call it once.
func New() (*Bundle, error) {
	sub, err := fs.Sub(localesFS, "locales")
	if err != nil {
		return nil, fmt.Errorf("i18n: open locales: %w", err)
	}

	b := translate.NewBundle(language.English)
	if err := b.LoadFS(sub, "messages"); err != nil {
		return nil, fmt.Errorf("i18n: load locales: %w", err)
	}

	// The source language has no catalog on disk. An empty one makes every
	// lookup return the original English string.
	source, err := translate.Load(strings.NewReader(emptyCatalog))
	if err != nil {
		return nil, fmt.Errorf("i18n: source catalog: %w", err)
	}

	// Source language first, then the loaded catalogs, no duplicates.
	tags := []language.Tag{language.English}
	for _, t := range b.Languages() {
		if t != language.English {
			tags = append(tags, t)
		}
	}

	return &Bundle{
		bundle:  b,
		source:  source,
		tags:    tags,
		matcher: language.NewMatcher(tags),
	}, nil
}

// Languages returns the supported languages, the source language first.
func (b *Bundle) Languages() []language.Tag { return b.tags }

// Translator returns the translations for a language. The source language
// uses the empty catalog, so it always renders the original strings.
func (b *Bundle) Translator(tag language.Tag) *translate.Translations {
	if tag == language.English {
		return b.source
	}
	return b.bundle.Match(tag.String())
}

// Match resolves preferences, most important first, to a supported language.
func (b *Bundle) Match(prefs ...string) (language.Tag, *translate.Translations) {
	var want []language.Tag
	for _, p := range prefs {
		if strings.TrimSpace(p) == "" {
			continue
		}
		tags, _, err := language.ParseAcceptLanguage(strings.ReplaceAll(p, "_", "-"))
		if err != nil {
			continue
		}
		want = append(want, tags...)
	}
	if len(want) == 0 {
		return b.tags[0], b.Translator(b.tags[0])
	}
	_, idx, _ := b.matcher.Match(want...)
	tag := b.tags[idx]
	return tag, b.Translator(tag)
}

// Localizer carries the language resolved for a request and its catalog.
type Localizer struct {
	Tag language.Tag
	*translate.Translations
}

type ctxKey struct{}

// Middleware resolves the request language from ?lang=, the lang cookie and
// the Accept-Language header, in that order, and stores it in the context.
func (b *Bundle) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requested := strings.TrimSpace(r.URL.Query().Get("lang"))
		if requested == "" {
			if c, err := r.Cookie("lang"); err == nil {
				requested = strings.TrimSpace(c.Value)
			}
		}
		requested = strings.ReplaceAll(requested, "_", "-")

		if requested != "" && b.supported(requested) {
			if tag, err := language.Parse(requested); err == nil {
				http.SetCookie(w, &http.Cookie{
					Name:     "lang",
					Value:    tag.String(),
					Path:     "/",
					MaxAge:   365 * 24 * 60 * 60,
					SameSite: http.SameSiteLaxMode,
				})
			}
		}

		tag, tr := b.Match(requested, r.Header.Get("Accept-Language"))
		loc := &Localizer{Tag: tag, Translations: tr}

		w.Header().Set("Content-Language", tag.String())
		w.Header().Add("Vary", "Accept-Language")
		w.Header().Add("Vary", "Cookie")

		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, loc)))
	})
}

// supported reports whether the language or its base language is available.
func (b *Bundle) supported(pref string) bool {
	tag, err := language.Parse(strings.ReplaceAll(pref, "_", "-"))
	if err != nil {
		return false
	}
	base, _ := tag.Base()
	for _, t := range b.tags {
		if tb, _ := t.Base(); tb == base {
			return true
		}
	}
	return false
}

// From returns the request's localizer, or the source language when the
// middleware did not run.
func (b *Bundle) From(ctx context.Context) *Localizer {
	if loc, ok := ctx.Value(ctxKey{}).(*Localizer); ok && loc != nil {
		return loc
	}
	tag, tr := b.Match()
	return &Localizer{Tag: tag, Translations: tr}
}
