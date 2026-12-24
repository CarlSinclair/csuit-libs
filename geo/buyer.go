package geo

import "strings"

var dialCountries = map[string]string{
	"1": "US", "7": "RU", "20": "EG", "27": "ZA", "30": "GR", "31": "NL", "32": "BE", "33": "FR", "34": "ES",
	"36": "HU", "39": "IT", "40": "RO", "41": "CH", "43": "AT", "44": "GB", "45": "DK", "46": "SE", "47": "NO",
	"48": "PL", "49": "DE", "51": "PE", "52": "MX", "54": "AR", "55": "BR", "56": "CL", "57": "CO", "60": "MY",
	"61": "AU", "62": "ID", "63": "PH", "64": "NZ", "65": "SG", "66": "TH", "81": "JP", "82": "KR", "84": "VN",
	"86": "CN", "90": "TR", "91": "IN", "351": "PT", "352": "LU", "353": "IE", "354": "IS", "356": "MT",
	"357": "CY", "358": "FI", "359": "BG", "370": "LT", "371": "LV", "372": "EE", "385": "HR", "386": "SI",
	"420": "CZ", "421": "SK", "598": "UY", "852": "HK", "966": "SA", "971": "AE", "972": "IL",
}

var languageCountries = map[string]string{"fr": "FR", "de": "DE", "it": "IT", "ja": "JP", "ko": "KR", "ru": "RU", "zh": "CN"}

// CountryForPhone guesses a country from an international number's dial code.
// Numbers shared by several countries resolve to the largest one.
func CountryForPhone(number string) string {
	digits := strings.TrimLeft(strings.TrimPrefix(strings.TrimSpace(number), "+"), "0")
	for n := min(3, len(digits)); n > 0; n-- {
		if cc, ok := dialCountries[digits[:n]]; ok {
			return cc
		}
	}
	return ""
}

// CountryForLanguageTag guesses a country from a tag such as "pt-BR". A bare
// language spoken mainly in one country resolves to it; others return "".
func CountryForLanguageTag(tag string) string {
	lang, region, ok := strings.Cut(strings.ReplaceAll(strings.ToLower(strings.TrimSpace(tag)), "_", "-"), "-")
	if ok && len(region) == 2 {
		return strings.ToUpper(region)
	}
	return languageCountries[lang]
}
