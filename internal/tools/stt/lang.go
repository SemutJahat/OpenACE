package stt

import "strings"

// languageCodes maps the two-letter codes OpenACE uses to the BCP-47 codes
// Gemini Transcribe expects.
var languageCodes = map[string]string{
	"id": "id-ID", "en": "en-US", "ms": "ms-MY", "jv": "jv-ID", "su": "su-ID",
	"ja": "ja-JP", "ko": "ko-KR", "zh": "cmn-Hans-CN", "es": "es-ES", "pt": "pt-BR",
	"fr": "fr-FR", "de": "de-DE", "ar": "ar-SA", "hi": "hi-IN", "th": "th-TH", "vi": "vi-VN",
}

// LanguageCode is lang as Gemini Transcribe expects it: a full code
// ("pt-BR") is kept, a known two-letter code is expanded, and anything else
// is "" (let the model detect the language).
func LanguageCode(lang string) string {
	l := strings.TrimSpace(lang)
	if strings.Contains(l, "-") {
		return l
	}
	return languageCodes[strings.ToLower(l)]
}
