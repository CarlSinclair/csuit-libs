package webpush

import (
	"bytes"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/CarlSinclair/csuit-libs/apikit"
	"github.com/CarlSinclair/csuit-libs/logger"
	"github.com/golang-jwt/jwt/v5"
)

const fcmPrefix = "fcm:"
const fcmScope = "https://www.googleapis.com/auth/firebase.messaging"

var fcmClient = apikit.NewSafeClient(func(host string) error {
	if host == "oauth2.googleapis.com" || host == "fcm.googleapis.com" {
		return nil
	}
	return ErrInvalidPushEndpoint
})

type fcmAccount struct {
	ProjectID   string `json:"project_id"`
	ClientEmail string `json:"client_email"`
	PrivateKey  string `json:"private_key"`
	TokenURI    string `json:"token_uri"`
}

var fcm struct {
	mu      sync.Mutex
	loaded  bool
	acct    fcmAccount
	key     *rsa.PrivateKey
	token   string
	expires time.Time
}

func isFCMEndpoint(endpoint string) bool {
	return strings.HasPrefix(endpoint, fcmPrefix)
}

func validFCMToken(endpoint string) bool {
	token := strings.TrimPrefix(endpoint, fcmPrefix)
	return len(token) >= 20 && len(token) <= 400 && !strings.ContainsAny(token, " \t\r\n/")
}

func fcmLoadLocked() error {
	if fcm.loaded {
		return nil
	}
	path := strings.TrimSpace(os.Getenv("FCM_SERVICE_ACCOUNT_FILE"))
	if path == "" {
		return errors.New("FCM_SERVICE_ACCOUNT_FILE is not set")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("reading FCM service account %s: %w", path, err)
	}
	var acct fcmAccount
	if err := json.Unmarshal(raw, &acct); err != nil {
		return fmt.Errorf("parsing FCM service account %s: %w", path, err)
	}
	if acct.ProjectID == "" || acct.ClientEmail == "" || acct.PrivateKey == "" || acct.TokenURI == "" {
		return fmt.Errorf("FCM service account %s is missing project_id, client_email, private_key or token_uri", path)
	}
	key, err := jwt.ParseRSAPrivateKeyFromPEM([]byte(acct.PrivateKey))
	if err != nil {
		return fmt.Errorf("parsing FCM service account key %s: %w", path, err)
	}
	fcm.acct = acct
	fcm.key = key
	fcm.loaded = true
	return nil
}

func fcmAccess() (string, string, error) {
	fcm.mu.Lock()
	defer fcm.mu.Unlock()
	if err := fcmLoadLocked(); err != nil {
		return "", "", err
	}
	if fcm.token != "" && time.Now().Add(2*time.Minute).Before(fcm.expires) {
		return fcm.token, fcm.acct.ProjectID, nil
	}
	now := time.Now()
	assertion, err := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{
		"iss":   fcm.acct.ClientEmail,
		"scope": fcmScope,
		"aud":   fcm.acct.TokenURI,
		"iat":   now.Unix(),
		"exp":   now.Add(time.Hour).Unix(),
	}).SignedString(fcm.key)
	if err != nil {
		return "", "", fmt.Errorf("signing FCM token request: %w", err)
	}
	form := url.Values{"grant_type": {"urn:ietf:params:oauth:grant-type:jwt-bearer"}, "assertion": {assertion}}
	req, err := http.NewRequest(http.MethodPost, fcm.acct.TokenURI, strings.NewReader(form.Encode()))
	if err != nil {
		return "", "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := fcmClient.Do(req)
	if err != nil {
		return "", "", fmt.Errorf("requesting FCM access token: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	if resp.StatusCode != http.StatusOK {
		return "", "", fmt.Errorf("FCM access token request returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var out struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int64  `json:"expires_in"`
	}
	if err := json.Unmarshal(body, &out); err != nil || out.AccessToken == "" {
		return "", "", fmt.Errorf("FCM access token response unreadable: %v", err)
	}
	fcm.token = out.AccessToken
	fcm.expires = now.Add(time.Duration(out.ExpiresIn) * time.Second)
	return fcm.token, fcm.acct.ProjectID, nil
}

func sendFCM(sub PushSubscription, payload []byte) error {
	if !validFCMToken(sub.Endpoint) {
		if delErr := DeletePushSubscription(sub.UserID, sub.Endpoint); delErr != nil {
			logger.Error("sendFCM: removing subscription with invalid token failed user_id=%d err=%v", sub.UserID, delErr)
		}
		return ErrInvalidPushEndpoint
	}
	body, _, err := encryptWebPushMessage(sub, payload)
	if err != nil {
		return fmt.Errorf("encrypt failed: %w", err)
	}
	access, project, err := fcmAccess()
	if err != nil {
		return err
	}
	msg, err := json.Marshal(map[string]any{"message": map[string]any{
		"token":   strings.TrimPrefix(sub.Endpoint, fcmPrefix),
		"data":    map[string]string{"m": base64.RawURLEncoding.EncodeToString(body)},
		"android": map[string]any{"priority": "HIGH", "ttl": "86400s"},
	}})
	if err != nil {
		return err
	}
	req, err := http.NewRequest(http.MethodPost, "https://fcm.googleapis.com/v1/projects/"+project+"/messages:send", bytes.NewReader(msg))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+access)
	req.Header.Set("Content-Type", "application/json")
	resp, err := fcmClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<14))
	if resp.StatusCode == http.StatusNotFound || (resp.StatusCode == http.StatusBadRequest && bytes.Contains(respBody, []byte("INVALID_ARGUMENT")) && bytes.Contains(respBody, []byte("registration token"))) {
		if delErr := DeletePushSubscription(sub.UserID, sub.Endpoint); delErr != nil {
			logger.Error("sendFCM: prune dead token failed user_id=%d err=%v", sub.UserID, delErr)
		}
		return fmt.Errorf("device token expired (HTTP %d)", resp.StatusCode)
	}
	if resp.StatusCode == http.StatusUnauthorized {
		fcm.mu.Lock()
		fcm.token = ""
		fcm.mu.Unlock()
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("FCM returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(respBody)))
	}
	return nil
}

var ErrNoSubscription = errors.New("no push subscription for this user")

func SendTestToUser(userID int64, title, body, link string) error {
	subs, err := listPushSubscriptions(userID)
	if err != nil {
		return fmt.Errorf("listing subscriptions: %w", err)
	}
	if len(subs) == 0 {
		return ErrNoSubscription
	}
	payload, err := json.Marshal(webpushPayload{Title: title, Body: body, Link: link})
	if err != nil {
		return err
	}
	var failures []string
	for _, sub := range subs {
		if err := sendWebPush(sub, payload); err != nil {
			logger.Warn("SendTestToUser: send failed user_id=%d endpoint=%.40s err=%v", userID, sub.Endpoint, err)
			failures = append(failures, err.Error())
		}
	}
	if len(failures) == len(subs) {
		return fmt.Errorf("all %d deliveries failed: %s", len(subs), failures[0])
	}
	return nil
}
