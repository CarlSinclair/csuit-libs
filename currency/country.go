package currency

import "strings"

var countryCurrencies = map[string]string{
	"AE": "AED", "AR": "ARS", "AT": "EUR", "AU": "AUD", "BE": "EUR", "BG": "BGN", "BR": "BRL", "CA": "CAD",
	"CH": "CHF", "CL": "CLP", "CN": "CNY", "CO": "COP", "CY": "EUR", "CZ": "CZK", "DE": "EUR", "DK": "DKK",
	"EE": "EUR", "EG": "EGP", "ES": "EUR", "FI": "EUR", "FR": "EUR", "GB": "GBP", "GR": "EUR", "HK": "HKD",
	"HR": "EUR", "HU": "HUF", "ID": "IDR", "IE": "EUR", "IL": "ILS", "IN": "INR", "IS": "ISK", "IT": "EUR",
	"JP": "JPY", "KR": "KRW", "LT": "EUR", "LU": "EUR", "LV": "EUR", "MT": "EUR", "MX": "MXN", "MY": "MYR",
	"NL": "EUR", "NO": "NOK", "NZ": "NZD", "PE": "PEN", "PH": "PHP", "PL": "PLN", "PT": "EUR", "RO": "RON",
	"RU": "RUB", "SA": "SAR", "SE": "SEK", "SG": "SGD", "SI": "EUR", "SK": "EUR", "TH": "THB", "TR": "TRY",
	"US": "USD", "UY": "UYU", "VN": "VND", "ZA": "ZAR",
}

// ForCountry is the currency used in a country, or "" when unknown.
func ForCountry(cc string) string {
	return countryCurrencies[strings.ToUpper(strings.TrimSpace(cc))]
}
