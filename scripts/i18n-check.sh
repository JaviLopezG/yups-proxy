#!/usr/bin/env bash
set -uo pipefail

# Validates the entire i18n setup under internal/i18n/locales so contributors
# (and future maintainers) get clear, actionable diagnostics instead of silent
# runtime fallbacks to English.

LOCALES_DIR="internal/i18n/locales"
POT_FILE="${LOCALES_DIR}/messages.pot"

GREEN='\033[0;32m'
RED='\033[0;31m'
YELLOW='\033[0;33m'
BOLD='\033[1m'
RESET='\033[0m'

errors=0
checked_locales=()

fail() {
    echo -e "${RED}[FAIL]${RESET} $1" >&2
    ((errors++)) || true
}

hint() {
    echo -e "       ${YELLOW}Hint:${RESET} $1" >&2
}

ok() {
    echo -e "${GREEN}[PASS]${RESET} $1"
}

echo -e "${BOLD}Running YUPS i18n checks...${RESET}"

# 1. Verify required tools exist before running checks.
for cmd in go msgfmt msgattrib msgcmp diff; do
    if ! command -v "$cmd" >/dev/null 2>&1; then
        fail "Required command '$cmd' is not installed."
        if [[ "$cmd" == msg* ]]; then
            hint "Install GNU gettext (e.g. 'sudo apt install gettext' or 'brew install gettext')."
        fi
    fi
done

if [[ $errors -gt 0 ]]; then
    exit 1
fi

# 2. Verify base locales directory and master .pot template exist.
if [[ ! -d "$LOCALES_DIR" ]]; then
    fail "Missing locales directory: $LOCALES_DIR"
    exit 1
fi

if [[ ! -s "$POT_FILE" ]]; then
    fail "Missing or empty template file: $POT_FILE"
    hint "Run 'make i18n' to generate $POT_FILE from source code and templates."
    exit 1
fi

# 3. Verify messages.pot is in sync with source code and templates.
tmp_pot="$(mktemp /tmp/yups-messages.XXXXXX.pot)"
trap 'rm -f "$tmp_pot"' EXIT

if ! go tool gobabel extract -c Translators: -o "$tmp_pot" . ; then
    fail "Failed to extract translatable strings with gobabel."
else
    # Ignore POT-Creation-Date so timestamps alone do not fail CI.
    pot_diff="$(diff -I '^"POT-Creation-Date' -u "$POT_FILE" "$tmp_pot" || true)"
    if [[ -n "$pot_diff" ]]; then
        fail "$POT_FILE is out of date with templates/Go code."
        echo "$pot_diff" >&2
        hint "Run 'make i18n' to regenerate $POT_FILE and sync all .po files (never edit $POT_FILE by hand)."
    else
        ok "$POT_FILE is up to date"
    fi
fi

# 4. Inspect entries directly inside internal/i18n/locales/.
#    Only messages.pot and valid locale directories (xx or xx-YY) belong here.
shopt -s nullglob dotglob
for entry in "$LOCALES_DIR"/*; do
    base="$(basename "$entry")"

    if [[ "$entry" == "$POT_FILE" ]]; then
        continue
    fi

    if [[ ! -d "$entry" ]]; then
        fail "Unexpected file in $LOCALES_DIR: '$base'"
        hint "Only 'messages.pot' and locale subdirectories (e.g. 'ca', 'es', 'pt-BR') are allowed here."
        continue
    fi

    # Enforce xx (ISO 639-1) or xx-YY (language + uppercase region, hyphenated).
    if [[ ! "$base" =~ ^[a-z]{2}(-[A-Z]{2})?$ ]]; then
        fail "Invalid locale directory name '$entry'."
        hint "Use 2 lowercase letters (e.g. 'es') or 2 lowercase + hyphen + 2 uppercase letters (e.g. 'pt-BR', not 'pt_BR' or 'ES')."
        continue
    fi

    # English is embedded as an empty fallback catalog in internal/i18n/i18n.go,
    # so a locales/en catalog would be silently ignored by Translator(en).
    if [[ "$base" == "en" ]]; then
        fail "Locale directory '$entry' is not allowed."
        hint "English is the source language in code/templates and does not use a .po catalog."
        continue
    fi

    checked_locales+=("$base")

    # 5. Validate directory layout inside <locale>/.
    for sub in "$entry"/*; do
        sub_base="$(basename "$sub")"
        if [[ "$sub_base" != "LC_MESSAGES" ]]; then
            fail "Unexpected entry '$sub' inside locale directory '$base'."
            hint "Only the 'LC_MESSAGES' subdirectory is allowed inside '$entry'."
        fi
    done

    lc_dir="${entry}/LC_MESSAGES"
    if [[ ! -d "$lc_dir" ]]; then
        fail "Missing 'LC_MESSAGES' directory in '$entry'."
        hint "Expected layout: $entry/LC_MESSAGES/messages.po (required by gobabel's LoadFS)."
        continue
    fi

    po_file="${lc_dir}/messages.po"
    if [[ ! -f "$po_file" ]]; then
        fail "Missing catalog file: '$po_file'."
        hint "Create it with: msginit -i $POT_FILE -o $po_file -l $base --no-translator"
        continue
    fi

    if [[ ! -s "$po_file" ]]; then
        fail "Catalog file is empty: '$po_file'."
        continue
    fi

    # Reject compiled .mo files, editor backups (*~), or misnamed .po files.
    for lc_entry in "$lc_dir"/*; do
        lc_base="$(basename "$lc_entry")"
        if [[ "$lc_base" != "messages.po" ]]; then
            fail "Unexpected file or directory in '$lc_dir': '$lc_base'."
            hint "Only 'messages.po' should exist here (do not commit .mo or backup files)."
        fi
    done

    # 6. Validate PO syntax, format specifiers (%s/%v), and plural headers.
    if ! msgfmt_out="$(msgfmt -c -o /dev/null "$po_file" 2>&1)"; then
        fail "msgfmt validation failed for '$po_file':"
        echo "$msgfmt_out" >&2
        hint "Check quotes, header fields, plural counts, and placeholders (%s, %v, %d)."
    else
        ok "$po_file passed msgfmt -c"
    fi

    # 7. Validate required PO headers (Language, UTF-8 charset, Plural-Forms).
    lang_underscore="${base/-/_}"
    if ! grep -Eq "^\"Language: (${base}|${lang_underscore})\\\\n\"$" "$po_file"; then
        fail "Header 'Language:' in '$po_file' does not match directory '$base'."
        hint "Ensure the PO header contains '\"Language: $base\\n\"'."
    fi

    if ! grep -Eiq '^"Content-Type: text/plain; charset=UTF-8\\n"$' "$po_file"; then
        fail "Header 'Content-Type' in '$po_file' must specify UTF-8."
        hint "Ensure the PO header contains '\"Content-Type: text/plain; charset=UTF-8\\n\"'."
    fi

    if ! grep -Eq '^"Plural-Forms: nplurals=[0-9]+; plural=.*\\n"$' "$po_file"; then
        fail "Missing or invalid 'Plural-Forms:' header in '$po_file'."
        hint "Example for 2-form languages: '\"Plural-Forms: nplurals=2; plural=(n != 1);\\n\"'."
    fi

    # 8. Ensure catalog is synchronized with messages.pot.
    if ! msgcmp_out="$(msgcmp "$po_file" "$POT_FILE" 2>&1)"; then
        fail "'$po_file' is missing messages from '$POT_FILE':"
        echo "$msgcmp_out" >&2
        hint "Run 'make i18n' to sync new strings into '$po_file', then translate them."
    fi

    # 9. Reject untranslated strings (would silently render in English).
    untranslated="$(msgattrib --untranslated --no-obsolete "$po_file")"
    if [[ -n "$untranslated" ]]; then
        fail "'$po_file' contains untranslated entries (empty msgstr):"
        echo "$untranslated" | grep -E '^(msgid|msgid_plural) ' >&2 || echo "$untranslated" >&2
        hint "Translate every msgstr in '$po_file'."
    fi

    # 10. Reject fuzzy entries (gettext/gobabel ignores fuzzy entries at runtime).
    fuzzy="$(msgattrib --only-fuzzy --no-obsolete "$po_file")"
    if [[ -n "$fuzzy" ]]; then
        fail "'$po_file' contains fuzzy entries (ignored at runtime until reviewed):"
        echo "$fuzzy" | grep -E '^(#,|msgid) ' >&2 || echo "$fuzzy" >&2
        hint "Verify each fuzzy translation and remove its '#, fuzzy' line."
    fi

    # 11. Reject obsolete (#~) entries so dead translations do not accumulate.
    obsolete="$(msgattrib --only-obsolete "$po_file")"
    if [[ -n "$obsolete" ]]; then
        fail "'$po_file' contains obsolete (#~) entries:"
        echo "$obsolete" | head -n 10 >&2
        hint "Remove obsolete entries with: msgattrib --no-obsolete -o '$po_file' '$po_file'"
    fi
done
shopt -u nullglob dotglob

if [[ ${#checked_locales[@]} -eq 0 ]]; then
    fail "No translation catalogs found under $LOCALES_DIR."
    hint "Add a locale directory like $LOCALES_DIR/es/LC_MESSAGES/messages.po."
fi

echo ""
if [[ $errors -gt 0 ]]; then
    echo -e "${RED}i18n check failed with ${errors} error(s).${RESET}" >&2
    exit 1
fi

echo -e "${GREEN}All i18n checks passed!${RESET} (checked ${#checked_locales[@]} locale(s): ${checked_locales[*]})"
