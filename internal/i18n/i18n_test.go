package i18n

import (
	"fmt"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"unicode"
)

// A language that forgot a string would paint blank labels. Reflection is fine
// here: it runs in tests, never on a paint path.
func TestEveryLanguageFillsEveryMessage(t *testing.T) {
	for _, language := range []Language{English, Chinese, TraditionalChinese} {
		checkFilled(t, reflect.ValueOf(For(language)), language.String())
	}
}

func TestTraditionalCatalogIsTranslated(t *testing.T) {
	compareCatalogs(t, reflect.ValueOf(For(English)), reflect.ValueOf(For(TraditionalChinese)), "")
}

// traditional.go is generated, so a catalog that was not regenerated or a word
// the converter missed shows up here. These characters exist only in Simplified.
func TestTraditionalCatalogHasNoSimplifiedCharacters(t *testing.T) {
	checkNoSimplified(t, reflect.ValueOf(For(TraditionalChinese)), "")
}

func checkNoSimplified(t *testing.T, value reflect.Value, path string) {
	t.Helper()
	switch value.Kind() {
	case reflect.String:
		if strings.ContainsAny(value.String(), "这为发设务网络输连载码关开请") {
			t.Errorf("%s: %q has Simplified characters", path, value.String())
		}
	case reflect.Struct:
		for index := 0; index < value.NumField(); index++ {
			if field := value.Type().Field(index); field.PkgPath == "" {
				checkNoSimplified(t, value.Field(index), path+"."+field.Name)
			}
		}
	}
}

func TestChineseVariantFollowsScriptThenRegion(t *testing.T) {
	for tag, want := range map[string]Language{
		"zh":          Chinese,
		"zh-CN":       Chinese,
		"zh-Hans-CN":  Chinese,
		"zh-SG":       Chinese,
		"zh-Hans-TW":  Chinese,
		"zh-TW":       TraditionalChinese,
		"zh-HK":       TraditionalChinese,
		"zh-MO":       TraditionalChinese,
		"zh-Hant":     TraditionalChinese,
		"zh-Hant-CN":  TraditionalChinese,
		"zh_TW.UTF-8": TraditionalChinese,
		"zh_CN.UTF-8": Chinese,
	} {
		if got := ChineseVariant(tag); got != want {
			t.Errorf("ChineseVariant(%q) = %v, want %v", tag, got, want)
		}
	}
}

// checkFilled walks the nested catalogs: the fields of Messages hold other
// structs, so a shallow check would miss a missing tool or panel string.
func checkFilled(t *testing.T, value reflect.Value, path string) {
	t.Helper()
	switch value.Kind() {
	case reflect.String:
		if strings.TrimSpace(value.String()) == "" {
			t.Errorf("%s is empty", path)
		}
	case reflect.Struct:
		for index := 0; index < value.NumField(); index++ {
			field := value.Type().Field(index)
			if field.PkgPath != "" {
				continue
			}
			checkFilled(t, value.Field(index), path+"."+field.Name)
		}
	}
}

// The Chinese catalog must not silently fall back to English text for the
// strings a user reads constantly, and format strings must keep their verbs.
func TestChineseCatalogIsTranslated(t *testing.T) {
	compareCatalogs(t, reflect.ValueOf(For(English)), reflect.ValueOf(For(Chinese)), "")
}

func compareCatalogs(t *testing.T, english, chinese reflect.Value, prefix string) {
	t.Helper()
	for index := 0; index < english.NumField(); index++ {
		field := english.Type().Field(index)
		if field.PkgPath != "" {
			continue
		}
		name := prefix + field.Name
		en, zh := english.Field(index), chinese.Field(index)
		if en.Kind() == reflect.Struct {
			compareCatalogs(t, en, zh, name+".")
			continue
		}
		if en.Kind() != reflect.String {
			continue
		}
		if strings.Count(en.String(), "%") != strings.Count(zh.String(), "%") {
			t.Errorf("%s: verbs differ between %q and %q", name, en, zh)
		}
		if strings.HasSuffix(field.Name, "Fmt") && hasWords(en.String()) && !hasHan(zh.String()) {
			t.Errorf("%s: %q has no Chinese text", name, zh)
		}
	}
}

// formatVerb matches a printf directive, so a purely numeric format like
// "%d × %d" is not mistaken for untranslated words.
var formatVerb = regexp.MustCompile(`%[-+ #0-9.*]*[A-Za-z]`)

func hasWords(text string) bool {
	for _, r := range formatVerb.ReplaceAllString(text, "") {
		if unicode.IsLetter(r) {
			return true
		}
	}
	return false
}

func hasHan(value string) bool {
	for _, r := range value {
		if unicode.Is(unicode.Han, r) {
			return true
		}
	}
	return false
}

// The organize notices name the server and the download folder in the places
// the sentence puts them. The caller passes (server, folder); a translated
// sentence that swaps the two reads as a different folder, so each language
// is formatted and checked against the sentence it ships.
func TestOrganizeDownloadNoticesKeepServerAndFolderInPlace(t *testing.T) {
	for _, test := range []struct {
		language Language
		want     string
	}{
		{English, "The folders for SERVER could not be created safely inside BASE"},
		{Chinese, "无法在 BASE 内安全创建服务器 SERVER"},
		{TraditionalChinese, "無法在 BASE 內安全建立伺服器 SERVER"},
	} {
		tools := For(test.language).Tools
		for name, format := range map[string]string{
			"unavailable": tools.FilesDownloadOrganizeUnavailableFmt,
			"canceled":    tools.FilesDownloadOrganizeCanceledFmt,
		} {
			formatted := fmt.Sprintf(format, "SERVER", "BASE")
			if !strings.Contains(formatted, test.want) {
				t.Errorf("%s %s notice = %q; want it to say %q", test.language, name, formatted, test.want)
			}
		}
		capability := fmt.Sprintf(tools.ArchiveToolCapabilityFmt, "ZIPTOOL", "ZIPALTERNATIVE")
		if !strings.Contains(capability, "ZIPTOOL") || !strings.Contains(capability, "ZIPALTERNATIVE") {
			t.Errorf("%s capability notice lost a name: %q", test.language, capability)
		}
		if strings.Index(capability, "ZIPTOOL") > strings.Index(capability, "ZIPALTERNATIVE") {
			t.Errorf("%s capability notice puts the alternative before the tool: %q", test.language, capability)
		}
	}
}
