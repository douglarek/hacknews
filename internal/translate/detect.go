package translate

import "unicode"

// NeedsTranslation reports whether text looks like it is in a language other
// than target. It only looks at writing systems, so automatic translation can
// skip text that is already in the interface language before making a network
// request.
//
// The check is deliberately conservative. Chinese and Japanese both use Han
// characters, so kana marks Japanese; Hangul marks Korean. Two languages that
// share a script, such as English and French, cannot be told apart here, and
// Latin text is treated as already in a Latin-script target language. For
// mixed Chinese and Latin text, two Han characters count as enough to outweigh
// one Latin letter, matching the denser information per character.
func NeedsTranslation(target string, segments []string) bool {
	var han, kana, hangul, latin, other int
	for _, segment := range segments {
		for _, r := range segment {
			switch {
			case unicode.Is(unicode.Han, r):
				han++
			case unicode.Is(unicode.Hiragana, r), unicode.Is(unicode.Katakana, r):
				kana++
			case unicode.Is(unicode.Hangul, r):
				hangul++
			case unicode.Is(unicode.Latin, r):
				latin++
			case unicode.IsLetter(r):
				other++
			}
		}
	}
	nonLatin := han + kana + hangul + other
	if latin+nonLatin == 0 {
		return false
	}
	switch TargetLanguage(target) {
	case "zh-Hans", "zh-Hant":
		if kana > 0 || hangul > 0 || other > 0 {
			return true
		}
		return han == 0 || han*2 < latin
	case "ja":
		return kana == 0
	case "ko":
		return hangul == 0
	default:
		return latin <= nonLatin
	}
}
