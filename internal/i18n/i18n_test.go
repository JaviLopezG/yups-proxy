package i18n

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"golang.org/x/text/language"
)

func mustNewBundle(t *testing.T) *Bundle {
	t.Helper()
	b, err := New()
	if err != nil {
		t.Fatalf("New() failed: %v", err)
	}
	return b
}

func TestBundleLoadsLanguages(t *testing.T) {
	b := mustNewBundle(t)
	langs := b.Languages()
	if len(langs) == 0 {
		t.Fatal("expected at least the source language")
	}
	if langs[0] != language.English {
		t.Fatalf("expected source language en first, got %q", langs[0])
	}

	seen := make(map[language.Tag]bool, len(langs))
	for _, tag := range langs {
		if seen[tag] {
			t.Errorf("duplicate language tag %q in Languages()", tag)
		}
		seen[tag] = true

		if tr := b.Translator(tag); tr == nil {
			t.Errorf("Translator(%q) returned nil", tag)
		}
	}

	for _, want := range []language.Tag{language.Catalan, language.Spanish} {
		if !slices.Contains(langs, want) {
			t.Errorf("expected embedded language %q in %v", want, langs)
		}
	}

	if got := b.Translator(language.English).Gettext("Home"); got != "Home" {
		t.Errorf("expected English source string 'Home', got %q", got)
	}
}

func TestMatchLanguagePreferences(t *testing.T) {
	b := mustNewBundle(t)

	tests := []struct {
		name     string
		prefs    []string
		wantTag  language.Tag
		wantHome string
	}{
		{
			name:     "EmptyPreferencesFallbackToEnglish",
			prefs:    nil,
			wantTag:  language.English,
			wantHome: "Home",
		},
		{
			name:     "WhitespaceAndInvalidFallbackToEnglish",
			prefs:    []string{"  ", "not-a-valid-header;;;"},
			wantTag:  language.English,
			wantHome: "Home",
		},
		{
			name:     "ExactCatalan",
			prefs:    []string{"ca"},
			wantTag:  language.Catalan,
			wantHome: "Inici",
		},
		{
			name:     "ExactSpanish",
			prefs:    []string{"es"},
			wantTag:  language.Spanish,
			wantHome: "Inicio",
		},
		{
			name:     "RegionalSpanishWithFallback",
			prefs:    []string{"es-ES,es;q=0.5"},
			wantTag:  language.Spanish,
			wantHome: "Inicio",
		},
		{
			name:     "RegionalSpanishWithoutGenericTag",
			prefs:    []string{"es-AR"},
			wantTag:  language.Spanish,
			wantHome: "Inicio",
		},
		{
			name:     "RegionalCatalan",
			prefs:    []string{"ca-ES"},
			wantTag:  language.Catalan,
			wantHome: "Inici",
		},
		{
			name:     "RegionalEnglish",
			prefs:    []string{"en-US"},
			wantTag:  language.English,
			wantHome: "Home",
		},
		{
			name:     "UnderscoreNormalizedToHyphen",
			prefs:    []string{"es_MX"},
			wantTag:  language.Spanish,
			wantHome: "Inicio",
		},
		{
			name:     "QualityWeightPrefersEnglishOverCatalan",
			prefs:    []string{"en-US,en;q=0.9,ca;q=0.7"},
			wantTag:  language.English,
			wantHome: "Home",
		},
		{
			name:     "SkipsUnsupportedAndMatchesNext",
			prefs:    []string{"fr-FR,fr;q=0.9,es-CO;q=0.8"},
			wantTag:  language.Spanish,
			wantHome: "Inicio",
		},
		{
			name:     "UnsupportedLanguageFallsBackToEnglish",
			prefs:    []string{"fr-FR,de;q=0.8"},
			wantTag:  language.English,
			wantHome: "Home",
		},
		{
			name:     "ExplicitFirstPrefOverridesAcceptLanguage",
			prefs:    []string{"ca", "es-ES,es;q=0.9"},
			wantTag:  language.Catalan,
			wantHome: "Inici",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tag, tr := b.Match(tc.prefs...)
			if tag != tc.wantTag {
				t.Fatalf("Match(%v) returned tag %q, want %q", tc.prefs, tag, tc.wantTag)
			}
			if got := tr.Gettext("Home"); got != tc.wantHome {
				t.Errorf("Gettext('Home') for %q = %q, want %q", tag, got, tc.wantHome)
			}
		})
	}
}

func TestPluralTranslations(t *testing.T) {
	b := mustNewBundle(t)

	cases := []struct {
		lang     string
		singular string
		plural   string
	}{
		{lang: "en", singular: "%d entry", plural: "%d entries"},
		{lang: "ca", singular: "%d entrada", plural: "%d entrades"},
		{lang: "es", singular: "%d entrada", plural: "%d entradas"},
	}

	for _, tc := range cases {
		t.Run(tc.lang, func(t *testing.T) {
			_, tr := b.Match(tc.lang)
			if got := tr.NGettext("%d entry", "%d entries", 1); got != tc.singular {
				t.Errorf("NGettext(1) = %q, want %q", got, tc.singular)
			}
			if got := tr.NGettext("%d entry", "%d entries", 2); got != tc.plural {
				t.Errorf("NGettext(2) = %q, want %q", got, tc.plural)
			}
		})
	}
}

func TestMiddlewareResolutionAndPrecedence(t *testing.T) {
	b := mustNewBundle(t)

	tests := []struct {
		name           string
		target         string
		cookie         string
		acceptLang     string
		wantTag        string
		wantSetCookie  string
		wantNoSetCook  bool
	}{
		{
			name:          "DefaultsToEnglish",
			target:        "/",
			wantTag:       "en",
			wantNoSetCook: true,
		},
		{
			name:          "UsesAcceptLanguageRegionalSpanish",
			target:        "/",
			acceptLang:    "es-ES,es;q=0.5",
			wantTag:       "es",
			wantNoSetCook: true,
		},
		{
			name:          "UsesAcceptLanguageCatalanWithQuality",
			target:        "/",
			acceptLang:    "ca;q=0.7",
			wantTag:       "ca",
			wantNoSetCook: true,
		},
		{
			name:          "CookieOverridesAcceptLanguage",
			target:        "/",
			cookie:        "ca",
			acceptLang:    "es-ES,es;q=0.9",
			wantTag:       "ca",
			wantSetCookie: "ca",
		},
		{
			name:          "QueryOverridesCookieAndAcceptLanguage",
			target:        "/?lang=es",
			cookie:        "ca",
			acceptLang:    "ca",
			wantTag:       "es",
			wantSetCookie: "es",
		},
		{
			name:          "QueryRegionalNormalizesAndSetsCookie",
			target:        "/?lang=es_AR",
			wantTag:       "es",
			wantSetCookie: "es-AR",
		},
		{
			name:          "UnsupportedQueryDoesNotSetCookieAndFallsBack",
			target:        "/?lang=fr",
			acceptLang:    "ca",
			wantTag:       "ca",
			wantNoSetCook: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var gotLoc *Localizer
			handler := b.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				gotLoc = b.From(r.Context())
				w.WriteHeader(http.StatusOK)
			}))

			req := httptest.NewRequest(http.MethodGet, tc.target, nil)
			if tc.cookie != "" {
				req.AddCookie(&http.Cookie{Name: "lang", Value: tc.cookie})
			}
			if tc.acceptLang != "" {
				req.Header.Set("Accept-Language", tc.acceptLang)
			}

			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)

			if gotLoc == nil {
				t.Fatal("expected Localizer in request context")
			}
			if gotLoc.Tag.String() != tc.wantTag {
				t.Errorf("resolved tag = %q, want %q", gotLoc.Tag.String(), tc.wantTag)
			}
			if gotCL := rec.Header().Get("Content-Language"); gotCL != tc.wantTag {
				t.Errorf("Content-Language = %q, want %q", gotCL, tc.wantTag)
			}

			vary := strings.Join(rec.Header().Values("Vary"), ", ")
			if !strings.Contains(vary, "Accept-Language") || !strings.Contains(vary, "Cookie") {
				t.Errorf("Vary header %q must include Accept-Language and Cookie", vary)
			}

			var langCookie *http.Cookie
			for _, c := range rec.Result().Cookies() {
				if c.Name == "lang" {
					langCookie = c
					break
				}
			}
			if tc.wantNoSetCook && langCookie != nil {
				t.Errorf("expected no Set-Cookie for lang, got %q", langCookie.Value)
			}
			if !tc.wantNoSetCook {
				if langCookie == nil {
					t.Fatalf("expected Set-Cookie lang=%q, got none", tc.wantSetCookie)
				}
				if langCookie.Value != tc.wantSetCookie {
					t.Errorf("Set-Cookie lang = %q, want %q", langCookie.Value, tc.wantSetCookie)
				}
			}
		})
	}
}

func TestFromContextFallback(t *testing.T) {
	b := mustNewBundle(t)
	loc := b.From(context.Background())
	if loc == nil {
		t.Fatal("expected non-nil Localizer")
	}
	if loc.Tag != language.English {
		t.Errorf("expected English fallback, got %q", loc.Tag)
	}
	if got := loc.Gettext("Home"); got != "Home" {
		t.Errorf("expected 'Home', got %q", got)
	}
}
