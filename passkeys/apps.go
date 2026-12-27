package passkeys

import (
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/CarlSinclair/csuit-libs/logger"
)

// AssetLinksPath is where a phone checks which apps may use this site's passkeys.
const AssetLinksPath = "/.well-known/assetlinks.json"

// App is an Android app of the site: its package and the SHA-256 fingerprint of
// the certificate it is signed with, as keytool prints it.
type App struct {
	Package string
	Cert    string
}

func (a App) sum() ([]byte, error) {
	b, err := hex.DecodeString(strings.ReplaceAll(a.Cert, ":", ""))
	if err != nil || len(b) != 32 {
		return nil, fmt.Errorf("app %s: the certificate fingerprint is not a SHA-256 sum", a.Package)
	}
	return b, nil
}

// origin is what the phone writes in the place of the site's address.
func (a App) origin() (string, error) {
	b, err := a.sum()
	if err != nil {
		return "", err
	}
	return "android:apk-key-hash:" + base64.RawURLEncoding.EncodeToString(b), nil
}

// AssetLinks serves [AssetLinksPath] for the service's apps.
func (s *Service) AssetLinks(w http.ResponseWriter, r *http.Request) {
	type target struct {
		Namespace string   `json:"namespace"`
		Package   string   `json:"package_name"`
		Certs     []string `json:"sha256_cert_fingerprints"`
	}
	type link struct {
		Relation []string `json:"relation"`
		Target   target   `json:"target"`
	}
	out := []link{}
	for _, a := range s.Apps {
		if _, err := a.sum(); err != nil {
			logger.Error("AUTH asset_links %v", err)
			continue
		}
		// A phone only makes a passkey for the site when it is also told that the app may open its addresses.
		out = append(out, link{[]string{"delegate_permission/common.handle_all_urls", "delegate_permission/common.get_login_creds"}, target{"android_app", a.Package, []string{strings.ToUpper(a.Cert)}}})
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	if err := json.NewEncoder(w).Encode(out); err != nil {
		logger.WriteFailed("asset links", err, r, "")
	}
}
